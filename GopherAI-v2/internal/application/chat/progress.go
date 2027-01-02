package chat

import (
	agentruntime "GopherAI/internal/agent/runtime"
	"GopherAI/internal/domain/chat"
	"slices"
	"strconv"
)

// Progress 是发送过程中的阶段进度。
type Progress = chat.Progress

type activeTool struct {
	chat.Progress
	input string
}

func (g *Generation) Advance(stage, input, message string) (chat.Progress, bool, error) {
	return g.advance("", stage, input, message)
}

func (g *Generation) advance(id, stage, input, message string) (chat.Progress, bool, error) {
	phase := "executing"
	if id == "" {
		switch stage {
		case "preparing", "generating":
			phase = stage
		case "retry":
			phase = "retrying"
		case "screening":
			phase = "verifying"
		}
	}
	return g.advancePhase(id, stage, phase, input, message)
}

// Phase is independent of the protocol type. It cannot create a tool step.
func (g *Generation) advancePhase(id, stage, phase, input, message string) (chat.Progress, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped || g.finalized {
		return chat.Progress{}, false, ErrStopped
	}
	if g.progress.Type == stage && g.progress.Phase == phase && (stage == "generating" || stage == "preparing") {
		return g.progress, false, nil
	}
	if id != "" {
		for _, a := range g.active {
			if a.StepID == id {
				return chat.Progress{}, false, chat.ErrTurnConflict
			}
		}
		for _, s := range g.steps {
			if s.StepID == id {
				return chat.Progress{}, false, chat.ErrTurnConflict
			}
		}
	}
	g.revision++
	if id == "" {
		g.stepSequence++
		id = "step-" + strconv.Itoa(g.stepSequence)
	}
	g.progress = chat.Progress{
		Phase: phase, RequestID: g.key.RequestID, ExecutionID: g.key.ExecutionID, StepID: id, Type: stage,
		Status: "running", Message: message,
	}
	switch stage {
	case "preparing", "generating", "screening", "retry":
	default:
		g.active = append(g.active, activeTool{g.progress, input})
	}
	return g.eventLocked(), true, nil
}

func (g *Generation) RecordStep(step chat.ToolStep) (chat.ToolStep, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped || g.finalized {
		return chat.ToolStep{}, ErrStopped
	}
	// New calls always have an execution-local ID. Legacy callbacks match
	// their input as well, so two different queries cannot trade results.
	for i, pending := range g.active {
		if step.StepID != "" && pending.StepID == step.StepID && pending.Type != step.Name {
			return chat.ToolStep{}, chat.ErrTurnConflict
		}
		if pending.Type != step.Name || (step.StepID != "" && pending.StepID != step.StepID) || (step.StepID == "" && pending.input != step.Input) {
			continue
		}
		step.StepID = pending.StepID
		g.active = slices.Delete(g.active, i, i+1)
		if g.progress.StepID == step.StepID || g.progress.Type == "retry" {
			g.progress = chat.Progress{}
			if n := len(g.active); n > 0 {
				g.progress = g.active[n-1].Progress
			}
		}
		break
	}
	if step.StepID == "" {
		g.stepSequence++
		step.StepID = "step-" + strconv.Itoa(g.stepSequence)
	}
	for _, old := range g.steps {
		if old.StepID == step.StepID {
			return chat.ToolStep{}, chat.ErrTurnConflict
		}
	}
	g.revision++
	g.steps = append(g.steps, step)
	return step, nil
}

func (g *Generation) Progress() (*chat.Progress, []chat.ToolStep, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped || g.finalized {
		return nil, nil, false
	}
	var current *chat.Progress
	if g.progress.StepID != "" {
		progress := g.eventLocked()
		current = &progress
	}
	return current, slices.Clone(g.steps), true
}

// Validate the whole batch before publishing a new revision. Progress and Finish
// read the same protected slice, including the IDs assigned by RecordStep.
func (g *Generation) reconcileSteps(execution string, changes []agentruntime.Revocation) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped || g.finalized {
		return ErrStopped
	}
	if execution != g.key.ExecutionID {
		return chat.ErrTurnConflict
	}
	changed := false
	for _, v := range changes {
		if v.Index < 0 || v.Index >= len(g.steps) {
			return chat.ErrTurnConflict
		}
		step := g.steps[v.Index]
		if step.Name != v.Name || step.Input != v.Input || (v.StepID != "" && step.StepID != v.StepID) || v.SourceRef == "" && v.StepID == "" {
			return chat.ErrTurnConflict
		}
		if step.Status == "failed" && step.ErrorCode == "out_of_scope" && step.SourceRef == "" {
			continue
		}
		if step.Status != "ok" || step.SourceRef != v.SourceRef {
			return chat.ErrTurnConflict
		}
		changed = true
	}
	if changed {
		for _, v := range changes {
			v.Apply(&g.steps[v.Index])
		}
		g.revision++
	}
	return nil
}

// Called under g.mu. Do not expose raw tool input, even for a retry.
func (g *Generation) activeLocked() *[]chat.ActiveStep {
	steps := make([]chat.ActiveStep, 0, len(g.active))
	if !g.stopped && !g.finalized {
		for _, a := range g.active {
			steps = append(steps, chat.ActiveStep{StepID: a.StepID, Type: a.Type, Message: a.Message, Status: a.Status})
		}
	}
	return &steps
}
func (g *Generation) eventLocked() chat.Progress {
	p := g.progress
	p.Status = "running"
	p.ActiveSteps = g.activeLocked()
	p.Revision = g.revision
	return p
}
func (g *Generation) returned(id string) (chat.Progress, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped || g.finalized {
		return chat.Progress{}, false, ErrStopped
	}
	for i := range g.active {
		a := &g.active[i]
		if a.StepID != id || a.Status == "checking" {
			continue
		}
		a.Status = "checking"
		g.revision++
		return g.eventLocked(), true, nil
	}
	return chat.Progress{}, false, nil
}

func (g *Generation) snapshotLocked(out *ProgressResult) {
	out.Revision = g.revision
	out.ActiveSteps = g.activeLocked()
	if !g.stopped && g.progress.StepID != "" {
		p := g.progress
		p.Status = "running"
		out.Progress = &p
	}
	out.Steps = slices.Clone(g.steps)
	out.TaskPlan = g.plan.Copy()
}

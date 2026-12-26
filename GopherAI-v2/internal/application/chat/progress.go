package chat

import (
	"GopherAI/internal/domain/chat"
	"slices"
	"strconv"
)

// Progress 是发送过程中的阶段进度。
type Progress = chat.Progress

func (g *Generation) Advance(stage, input, message string) (chat.Progress, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return chat.Progress{}, false, ErrStopped
	}
	if g.progress.Type == stage && (stage == "generating" || stage == "preparing") {
		return g.progress, false, nil
	}
	g.revision++
	g.stepSequence++
	g.progress = chat.Progress{
		RequestID: g.key.RequestID, StepID: "step-" + strconv.Itoa(g.stepSequence), Type: stage,
		Status: "running", Message: message,
	}
	g.toolInput = input
	return g.progress, true, nil
}

func (g *Generation) RecordStep(step chat.ToolStep) (chat.ToolStep, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return chat.ToolStep{}, ErrStopped
	}
	if g.progress.Type == step.Name {
		step.StepID = g.progress.StepID
		g.progress = chat.Progress{}
	}
	g.revision++
	g.steps = append(g.steps, step)
	return step, nil
}

// stoppedStep is called while Finish holds the generation lock.
func (g *Generation) stoppedStep() *chat.ToolStep {
	switch g.progress.Type {
	case "", "preparing", "generating", "screening":
		return nil
	}
	return &chat.ToolStep{
		StepID: g.progress.StepID, Name: g.progress.Type, Input: g.toolInput, Status: "stopped", Output: "已停止",
	}
}

func (g *Generation) Progress() (*chat.Progress, []chat.ToolStep, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped || g.finalized {
		return nil, nil, false
	}
	var current *chat.Progress
	if g.progress.StepID != "" {
		progress := g.progress
		current = &progress
	}
	return current, slices.Clone(g.steps), true
}

package chat

import (
	"context"
	"slices"

	"GopherAI/internal/domain/chat"
	"GopherAI/utils"
)

type ProgressResult struct {
	RequestID     string          `json:"requestId"`
	ExecutionID   string          `json:"executionId"`
	SessionID     string          `json:"sessionId"`
	UserMessageID uint            `json:"userMessageId"`
	Status        chat.TurnStatus `json:"status"`
	Revision      uint64          `json:"revision"`
	Changed       bool            `json:"changed"`
	StatusOnly    bool            `json:"statusOnly,omitempty"`
	Stopping      bool            `json:"stopping,omitempty"`
	Progress      *chat.Progress  `json:"progress,omitempty"`
	Steps         []chat.ToolStep `json:"steps,omitempty"`
	TaskPlan      *chat.Plan      `json:"taskPlan,omitempty"`
}

func (s *Service) GetProgress(ctx context.Context, owner, id, execution string, since uint64) (ProgressResult, error) {
	if !utils.IsUUID(id) || !utils.IsUUID(execution) {
		return ProgressResult{}, ErrInvalidAutoRequest
	}
	t, err := s.store.ReadProgress(ctx, owner, id)
	if err != nil {
		return ProgressResult{}, err
	}
	if t.ExecutionID != execution {
		return ProgressResult{}, chat.ErrExecutionConflict
	}
	out := ProgressResult{RequestID: id, ExecutionID: execution, SessionID: t.SessionID, UserMessageID: t.UserMessageID, Status: t.Status, Stopping: t.StopRequestedAt != nil}
	if t.Status != chat.Processing {
		return out, nil
	}
	g, ok := s.generations.Get(Execution{Owner: owner, RequestID: id, ExecutionID: execution})
	// Finalization may hold the mutex while saving. A poll must not wait for that transaction.
	if !ok || !g.mu.TryLock() {
		out.StatusOnly = true
		return out, nil
	}
	defer g.mu.Unlock()
	if g.finalized {
		out.StatusOnly = true
		return out, nil
	}
	out.Revision = g.revision
	out.Stopping = out.Stopping || g.stopped
	if g.revision > since {
		out.Changed = true
		if g.progress.StepID != "" {
			p := g.progress
			out.Progress = &p
		}
		out.Steps = slices.Clone(g.steps)
		out.TaskPlan = g.plan.Copy()
	}
	return out, nil
}

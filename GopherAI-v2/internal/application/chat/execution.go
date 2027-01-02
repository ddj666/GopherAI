package chat

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/identity"

	"context"
)

type ExecutionResult struct {
	Available bool             `json:"available"`
	Details   *metrics.Details `json:"details,omitempty"`
}

func (s *Service) GetExecution(ctx context.Context, owner, id, exec string) (ExecutionResult, error) {
	if owner == "" || !identity.IsUUID(id) || !identity.IsUUID(exec) {
		return ExecutionResult{}, ErrInvalidAutoRequest
	}
	turn, err := s.store.ReadExecution(ctx, owner, id)
	if err != nil {
		return ExecutionResult{}, err
	}
	if turn.ExecutionID != exec {
		return ExecutionResult{}, ErrTurnConflict
	}
	if turn.Status == chat.Processing {
		return ExecutionResult{}, nil
	}
	d := metrics.ReadDetails(turn.ExecutionMetrics, exec)
	return ExecutionResult{d != nil, d}, nil
}

package chat

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/identity"
	"GopherAI/internal/domain/storage"

	"context"
	"errors"
)

func (service *Service) StopAuto(ctx context.Context, owner, requestID, executionID string) (AutoResult, error) {
	if !identity.IsUUID(requestID) || !identity.IsUUID(executionID) {
		return AutoResult{}, ErrInvalidAutoRequest
	}
	key := Execution{Owner: owner, RequestID: requestID, ExecutionID: executionID}
	if err := service.store.RequestStop(ctx, owner, requestID, executionID); err != nil {
		if errors.Is(err, storage.ErrTemporary) {
			if g, ok := service.generations.Get(key); ok {
				g.stop()
			}
		}
		return AutoResult{}, err
	}
	if g, ok := service.generations.Get(key); ok {
		g.stop()
	}
	result, err := service.GetAutoResult(ctx, owner, requestID)
	if err == nil && result.ExecutionID != executionID {
		return AutoResult{}, chat.ErrExecutionConflict
	}
	return result, err
}

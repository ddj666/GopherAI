package chat

import (
	"GopherAI/utils"
	"context"
)

func (service *Service) StopAuto(ctx context.Context, owner, requestID, executionID string) (AutoResult, error) {
	if !utils.IsUUID(requestID) || !utils.IsUUID(executionID) {
		return AutoResult{}, ErrInvalidAutoRequest
	}
	if err := service.generations.Stop(ctx, Execution{Owner: owner, RequestID: requestID, ExecutionID: executionID}); err != nil {
		return AutoResult{}, err
	}
	return service.GetAutoResult(ctx, owner, requestID)
}

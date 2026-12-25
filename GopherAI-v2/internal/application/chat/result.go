package chat

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"GopherAI/utils"
	"context"
	"time"
)

type AutoResult struct {
	ErrorCode        string          `json:"errorCode,omitempty"`
	TaskPlan         *chat.Plan      `json:"taskPlan,omitempty"`
	ExecutionID      string          `json:"executionId,omitempty"`
	Progress         *chat.Progress  `json:"progress,omitempty"`
	RequestID        string          `json:"requestId"`
	SessionID        string          `json:"sessionId"`
	SessionTitle     string          `json:"sessionTitle,omitempty"`
	SessionCreatedAt time.Time       `json:"sessionCreatedAt"`
	SessionUpdatedAt time.Time       `json:"sessionUpdatedAt"`
	UserMessageID    uint            `json:"userMessageId"`
	ReplyID          *uint           `json:"replyId,omitempty"`
	Status           chat.TurnStatus `json:"status"`
	Content          string          `json:"Information,omitempty"`
	Question         string          `json:"question"`
	ImageID          string          `json:"imageId,omitempty"`
	model.ImageDimensions
	Sources   []string                 `json:"sources,omitempty"`
	Citations []model.DocumentCitation `json:"citations,omitempty"`
	Steps     []model.ToolStep         `json:"steps,omitempty"`
	Error     string                   `json:"message,omitempty"`
}

func autoResult(turn model.ChatTurn, question model.Message, conversation model.Session) AutoResult {
	return AutoResult{
		ExecutionID: turn.ExecutionID, TaskPlan: turn.VisiblePlan(), RequestID: turn.RequestID, SessionID: turn.SessionID, SessionTitle: conversation.Title,
		SessionCreatedAt: conversation.CreatedAt, SessionUpdatedAt: conversation.UpdatedAt,
		UserMessageID: turn.UserMessageID,
		ReplyID:       turn.ReplyID, Status: turn.Status, Question: question.Content, ImageID: question.ImageID,
		ImageDimensions: question.ImageDimensions,
		Sources:         turn.Sources, Citations: turn.Citations, Steps: turn.Steps, Error: turn.ErrorMessage, ErrorCode: chat.StoredFailureCode(turn.ErrorMessage),
	}
}

func (service *Service) GetAutoResult(ctx context.Context, userName, requestID string) (AutoResult, error) {
	if !utils.IsUUID(requestID) {
		return AutoResult{}, ErrInvalidAutoRequest
	}
	turn, err := service.store.ReadTurn(ctx, userName, requestID)
	if err != nil {
		return AutoResult{}, err
	}
	question, err := service.store.ReadTurnMessage(ctx, turn.UserMessageID)
	if err != nil {
		return AutoResult{}, err
	}
	result := autoResult(turn, question, service.autoSession(ctx, userName, turn.SessionID))
	if result.Status == model.ChatProcessing {
		key := Execution{Owner: userName, RequestID: requestID, ExecutionID: turn.ExecutionID}
		if run, found := service.generations.Get(key); found {
			if progress, steps, live := run.Progress(); live {
				result.Progress, result.Steps = progress, steps
				result.TaskPlan = run.Plan()
			}
		}
	}
	if turn.ReplyID != nil {
		reply, err := service.store.ReadTurnMessage(ctx, *turn.ReplyID)
		if err != nil {
			return AutoResult{}, err
		}
		result.Content = reply.Content
	}
	return result, nil
}

func (service *Service) autoSession(ctx context.Context, userName, sessionID string) model.Session {
	conversation, _ := service.store.ReadTurnSession(ctx, userName, sessionID)
	return conversation
}

package chat

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/identity"
	"GopherAI/model"

	"context"
	"time"
)

type AutoResult struct {
	ActiveSteps *[]chat.ActiveStep `json:"activeSteps,omitempty"`
	Revision    uint64             `json:"revision,omitempty"`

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
		Sources:         turn.Sources, Citations: turn.Citations, Steps: turn.Steps, Error: turn.ErrorMessage, ErrorCode: chat.FailureCode(turn.ErrorCode, turn.ErrorMessage),
	}
}

func (service *Service) GetAutoResult(ctx context.Context, userName, requestID string) (AutoResult, error) {
	if !identity.IsUUID(requestID) {
		return AutoResult{}, ErrInvalidAutoRequest
	}
	snap, err := service.store.ReadTurnResult(ctx, userName, requestID)
	if err != nil {
		return AutoResult{}, err
	}
	turn := snap.Turn
	result := autoResult(turn, snap.Question, snap.Session)
	if snap.Reply != nil {
		result.Content = snap.Reply.Content
	}
	if result.Status == model.ChatProcessing {
		key := Execution{Owner: userName, RequestID: requestID, ExecutionID: turn.ExecutionID}
		if run, found := service.generations.Get(key); found {
			run.mu.Lock()
			if !run.finalized {
				var snap ProgressResult
				run.snapshotLocked(&snap)
				result.Progress, result.Steps, result.TaskPlan = snap.Progress, snap.Steps, snap.TaskPlan
				result.ActiveSteps, result.Revision = snap.ActiveSteps, snap.Revision
			}
			run.mu.Unlock()
		}
	}
	return result, nil
}

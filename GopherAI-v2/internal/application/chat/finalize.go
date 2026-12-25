package chat

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"context"
	"errors"
	"log"
	"os"
	"time"
)

const replyFailed = "回复未完成，请重试此条消息。"

func (service *Service) finalizeTurn(ctx context.Context, generation *Generation, turn *model.ChatTurn, conversation *model.Session, result *AutoResult, cause error, hasImage bool) bool {
	failed := Outcome{Status: chat.Failed, Message: replyFailed}
	outcome := Outcome{Status: chat.Completed, Content: result.Content}
	if cause != nil {
		if errors.Is(cause, budget.ErrLimit) {
			failed.Message = budget.ErrLimit.Error()
		}
		if hasImage && errors.Is(cause, os.ErrNotExist) {
			failed.Message = chat.ErrImageNotFound.Error()
		}
		if !errors.Is(cause, ErrStopped) {
			log.Printf("auto chat request=%s generation failed: %v", turn.RequestID, cause)
		}
		outcome = failed
	}
	persist := func(outcome Outcome) error {
		saveCtx := ctx
		if outcome.Status != chat.Completed {
			var cancel context.CancelFunc
			saveCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
		}
		// Keep the last committed IDs and state if this transaction rolls back.
		pending := *turn
		session := *conversation
		pending.Steps = outcome.Steps
		pending.TaskPlan = generation.plan.Copy()
		terminal := string(outcome.Status)
		if outcome.Status == chat.Stopped {
			terminal = "canceled"
		}
		pending.TaskPlan.Finish(terminal)
		completed, replans := 0, 0
		if pending.TaskPlan != nil {
			replans = pending.TaskPlan.PlanVersion - 1
			for _, t := range pending.TaskPlan.Tasks {
				if t.Status == "completed" {
					completed++
				}
			}
		}
		reason := terminal
		if pending.TaskPlan != nil && pending.TaskPlan.Reason != "" && outcome.Status == chat.Completed {
			reason = pending.TaskPlan.Reason
		}
		pending.ExecutionMetrics = metrics.From(ctx).Execution(turn.ExecutionID, terminal, reason, completed, replans)
		var err error
		if outcome.Status == chat.Failed {
			err = service.failAutoTurn(saveCtx, &pending, outcome.Message)
		} else {
			if outcome.Status == chat.Stopped {
				pending.Citations, pending.ContextDocumentIDs, pending.PromptTokens = nil, nil, 0
			}
			err = service.saveAutoReply(saveCtx, turn.UserName, outcome.Content, outcome.Status, &pending, &session)
		}
		if err == nil {
			*turn, *conversation = pending, session
			result.TaskPlan = pending.TaskPlan
		}
		return err
	}
	outcome, err := generation.Finish(outcome, persist)
	if err != nil {
		log.Printf("auto chat request=%s save %s status: %v", turn.RequestID, outcome.Status, err)
		outcome, err = generation.Finish(failed, persist)
	}
	result.Steps = outcome.Steps
	if err != nil {
		log.Printf("auto chat request=%s save %s fallback: %v", turn.RequestID, outcome.Status, err)
		result.Status, result.Content, result.Error = chat.Failed, "", failed.Message
		return false
	}
	result.Status, result.Content, result.Error = outcome.Status, outcome.Content, outcome.Message
	result.ErrorCode = chat.StoredFailureCode(outcome.Message)
	if outcome.Status != chat.Failed {
		result.SessionTitle, result.SessionUpdatedAt = conversation.Title, conversation.UpdatedAt
		result.ReplyID, result.Citations = turn.ReplyID, turn.Citations
	}
	return true
}

package chat

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/storage"
	"GopherAI/model"
	"context"
	"errors"
	"log"
	"time"
)

var ErrUnconfirmed = errors.New("保存结果待确认，请检查发送结果。")

const replyFailed = "回复未完成，请重试此条消息。"

func (service *Service) finalizeTurn(ctx context.Context, generation *Generation, turn *model.ChatTurn, conversation *model.Session, result *AutoResult, cause error, hasImage bool) bool {

	outcome := Outcome{Status: chat.Completed, Content: result.Content}
	if cause != nil {
		outcome = failure(ctx, cause, hasImage)
		if !errors.Is(cause, ErrStopped) {
			log.Printf("auto chat request=%s failure=%s", turn.RequestID, outcome.Code)
		}
	}
	// Bound all attempts together, including reconciliation after a lost commit response.
	total, closeTotal := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer closeTotal()
	persist := func(outcome Outcome) error {
		saveCtx, cancel := context.WithTimeout(total, 5*time.Second)
		defer cancel()
		// Keep the last committed IDs and state if this transaction rolls back.
		pending := *turn
		session := *conversation
		pending.Steps = outcome.Steps
		pending.ErrorCode = outcome.Code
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
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		outcome, err = generation.Finish(outcome, persist)
		if err == nil {
			break
		}
		// No reply is retried until we can verify the current execution. Never call the model here.
		started := time.Now()
		check, end := context.WithTimeout(total, 2*time.Second)
		current, readErr := service.store.ReadTurn(check, turn.UserName, turn.RequestID)
		if readErr == nil && current.ExecutionID == turn.ExecutionID && current.Status != chat.Processing {
			saved, e := service.GetAutoResult(check, turn.UserName, turn.RequestID)
			end()
			confirmed := e == nil && saved.ExecutionID == turn.ExecutionID && saved.Status != chat.Processing
			metrics.From(ctx).ReconcileSave(started, confirmed)
			if !confirmed {
				return false
			}
			*result = saved
			log.Printf("turn_persist_reconciled execution=%s", turn.ExecutionID)
			return true
		}
		end()
		metrics.From(ctx).ReconcileSave(started, false)
		if readErr != nil || current.ExecutionID != turn.ExecutionID || current.LeaseToken != turn.LeaseToken || current.WorkerID != turn.WorkerID {
			break
		}
		if current.StopRequestedAt != nil && outcome.Status != chat.Stopped {
			generation.stop()
			continue
		}
		if errors.Is(err, chat.ErrTurnConflict) {
			break
		}
		if !errors.Is(err, storage.ErrTemporary) && !errors.Is(err, context.DeadlineExceeded) {
			if outcome.Status != chat.Completed {
				break
			}
			outcome = Outcome{Status: chat.Failed, Message: replyFailed, Code: chat.PersistenceFailed}
		}
		if attempt < 2 {
			select {
			case <-total.Done():
				return false
			case <-time.After(time.Duration(attempt+1) * 100 * time.Millisecond):
			}
		}
	}
	if err != nil {
		log.Printf("turn_persist_unconfirmed execution=%s", turn.ExecutionID)
		return false
	}
	result.Steps = outcome.Steps
	result.Status, result.Content, result.Error = outcome.Status, outcome.Content, outcome.Message
	result.ErrorCode = outcome.Code
	if outcome.Status != chat.Failed {
		result.SessionTitle, result.SessionUpdatedAt = conversation.Title, conversation.UpdatedAt
		result.ReplyID, result.Citations = turn.ReplyID, turn.Citations
	}
	return true
}

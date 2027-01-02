package chat

import (
	"GopherAI/common/chatimage"
	"GopherAI/common/metrics"
	"GopherAI/config"
	agentruntime "GopherAI/internal/agent/runtime"
	sessionapp "GopherAI/internal/application/session"

	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/identity"
	"GopherAI/model"

	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

var (
	ErrInvalidAutoRequest = errors.New("请检查消息内容和发送编号。")
	ErrTurnConflict       = chat.ErrTurnConflict
	ErrSessionBusy        = chat.ErrSessionBusy
	ErrRetryNotFound      = chat.ErrRetryNotFound
	ErrImageNotFound      = chat.ErrImageNotFound
)

type AutoRequest struct {
	ExpectedExecutionID         *string                          `json:"expectedExecutionId,omitempty"`
	ExpectedScopeVersion        *uint64                          `json:"expectedScopeVersion,string,omitempty"`
	ExpectedSelectedDocumentIDs []string                         `json:"expectedSelectedDocumentIds,omitempty"`
	ExecutionID                 string                           `json:"executionId"`
	ModelType                   string                           `json:"modelType"`
	RequestID                   string                           `json:"requestId"`
	SessionID                   string                           `json:"sessionId"`
	Question                    string                           `json:"question"`
	ImageID                     string                           `json:"imageId"`
	Retry                       bool                             `json:"retry"`
	DocumentScope               *sessionapp.DocumentScopeRequest `json:"documentScope"`
}

func (service *Service) SendAuto(ctx context.Context, userName string, req AutoRequest, start func(AutoResult) error, delta func(string) error, step func(model.ToolStep) error, progress func(Progress) error) (AutoResult, error) {
	req.Question = strings.TrimSpace(req.Question)
	if req.ExpectedExecutionID != nil && (!req.Retry || (*req.ExpectedExecutionID != "" && !identity.IsUUID(*req.ExpectedExecutionID)) || *req.ExpectedExecutionID == req.ExecutionID) ||
		(req.Retry && req.ExecutionID == "") || req.ModelType != "auto" || !identity.IsUUID(req.RequestID) || req.Question == "" || utf8.RuneCountInString(req.Question) > 10000 ||
		(req.ExecutionID != "" && !identity.IsUUID(req.ExecutionID)) || (req.SessionID != "" && !identity.IsUUID(req.SessionID)) || (req.ImageID != "" && !identity.IsUUID(req.ImageID)) ||
		(req.ExpectedScopeVersion == nil && req.ExpectedSelectedDocumentIDs != nil) ||
		(req.ExpectedScopeVersion != nil && (req.SessionID == "" || req.Retry)) ||
		(req.DocumentScope != nil && (req.SessionID != "" || req.Retry)) {
		return AutoResult{}, ErrInvalidAutoRequest
	}
	if req.ExecutionID == "" {
		req.ExecutionID = uuid.NewString()
	}
	seconds := config.AgentSettings().RequestTimeoutSeconds
	if seconds <= 0 {
		seconds = 120
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()

	var prepared PreparedTurn
	turn, question, run, err := service.prepareAutoTurn(ctx, userName, req, &prepared)
	if errors.Is(err, chat.ErrDuplicateTurn) {
		result, lookupErr := service.GetAutoResult(ctx, userName, req.RequestID)
		if lookupErr != nil {
			return AutoResult{}, lookupErr
		}
		if (req.SessionID != "" && req.SessionID != result.SessionID) || req.Question != result.Question || req.ImageID != result.ImageID {
			return AutoResult{}, ErrTurnConflict
		}
		return result, nil
	}
	if err != nil {
		return AutoResult{}, err
	}
	if !run {
		return service.GetAutoResult(ctx, userName, req.RequestID)
	}
	key := Execution{Owner: userName, RequestID: req.RequestID, ExecutionID: req.ExecutionID}
	work, tail, release := streamContext(ctx)
	defer release()
	generation, registered := service.generations.Register(work, key)
	if !registered {
		return service.GetAutoResult(ctx, userName, req.RequestID)
	}
	defer service.generations.Release(generation)
	metrics.From(ctx).BindExecution(key.ExecutionID)
	defer service.watchLease(generation, turn)()
	conversation := prepared.Session
	result := autoResult(turn, question, conversation)
	startStream := func() error {
		if start == nil {
			return nil
		}
		err := start(result)
		start = nil
		return err
	}
	publishProgress := func(event Progress, changed bool, err error) error {
		if err != nil || !changed || progress == nil {
			return err
		}
		if err := startStream(); err != nil {
			return err
		}
		if tail.disconnected() {
			if event.Phase == "reviewing" {
				return agentruntime.ErrPhaseWrite
			}
			return nil
		}
		if err := progress(event); err != nil {
			late := event.Type == "generating" && (event.Phase == "verifying" || event.Phase == "reviewing")
			interrupted := errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrStopped) || errors.Is(err, ErrTurnConflict)
			if late && (!interrupted || tail.disconnected() && errors.Is(err, context.Canceled)) {
				progress = nil // A broken connection cannot carry a saving notification either.
				return errors.Join(agentruntime.ErrPhaseWrite, err)
			}
			return err
		}
		return nil
	}
	// 工具步骤随轮次状态一起保存。流式回复在第一条步骤之前发送 start。
	update := func(stage, input, message string) error {
		return publishProgress(generation.Advance(stage, input, message))
	}
	startTool := func(id, name, input, message string) error {
		return publishProgress(generation.advance(id, name, input, message))
	}
	recordStep := func(value model.ToolStep) error {
		value, err := generation.RecordStep(value)
		if err != nil {
			return err
		}
		if step == nil {
			return nil
		}
		if err := startStream(); err != nil {
			return err
		}
		return step(value)
	}
	finalizing := false
	defer func() {
		cleanupCtx, cleanup := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cleanup()
		if !finalizing {
			turn.Steps = result.Steps
			turn.ErrorCode = chat.GenerationFailed
			if err := service.failAutoTurn(cleanupCtx, &turn, replyFailed); err != nil {
				log.Printf("auto chat request=%s save failure status unavailable", req.RequestID)
			}
		}
		if len(turn.DocumentIDs) > 0 {
			if err := service.documents.PurgeReleased(cleanupCtx, userName); err != nil {
				log.Printf("auto chat request=%s document cleanup deferred", req.RequestID)
			}
		}
	}()

	var sendDelta func(string) error
	if delta != nil {
		sendDelta = func(text string) error {
			if err := startStream(); err != nil {
				return err
			}
			if err := generation.Append(text); err != nil {
				return err
			}
			if strings.TrimSpace(text) != "" {
				metrics.From(ctx).Verified()
			}
			if tail.disconnected() {
				return nil
			}
			err := delta(text)
			if errors.Is(err, context.Canceled) && tail.disconnected() && generation.Context().Err() == nil {
				return nil
			}
			return err
		}
	}
	err = update("preparing", "", "正在准备回答")
	if err == nil {
		result.Content, err = service.generateTurn(generation.Context(), req, question, prepared, &turn,
			agentruntime.EventSink{Phase: func(phase, message string) error {
				return publishProgress(generation.advancePhase("", "generating", phase, "", message))
			}, Reconcile: generation.reconcileSteps, Plan: func(kind string, p *chat.Plan) error {
				if err := generation.UpdatePlan(p); err != nil {
					return err
				}
				if progress == nil {
					return nil
				}
				if err := startStream(); err != nil {
					return err
				}
				phase := "planning"
				if kind == "retry" {
					phase = "retrying"
				} else if kind == "task_update" {
					phase = "executing"
				}
				return progress(Progress{RequestID: req.RequestID, ExecutionID: req.ExecutionID, Type: kind, Phase: phase, Status: "running", StepID: "plan-" + strconv.Itoa(p.Sequence), Message: "正在处理任务", Plan: p})
			}, Returned: func(id string) error { return publishProgress(generation.returned(id)) }, StartTool: startTool, Progress: update, Step: recordStep, Delta: sendDelta})
	}
	if err == nil {
		err = generation.Context().Err()
	}
	if err == nil && strings.TrimSpace(result.Content) != "" {
		metrics.From(ctx).Verified()
	}
	if err == nil {
		// A failed progress write must not invalidate a response ready to persist.
		_ = publishProgress(generation.advancePhase("", "generating", "saving", "", "正在保存回答"))
	}
	if err == nil {
		err = generation.Context().Err()
	}
	finalizing = true
	if !service.finalizeTurn(ctx, generation, &turn, &conversation, &result, err, question.ImageID != "") {
		return AutoResult{}, ErrUnconfirmed
	}
	return result, nil
}

func (service *Service) prepareAutoTurn(ctx context.Context, userName string, req AutoRequest, prepared *PreparedTurn) (model.ChatTurn, model.Message, bool, error) {
	input := PrepareTurnInput{
		ExpectedExecutionID:  req.ExpectedExecutionID,
		ExpectedScopeVersion: req.ExpectedScopeVersion, ExpectedSelectedDocumentIDs: req.ExpectedSelectedDocumentIDs,
		WorkerID:    service.generations.worker,
		ExecutionID: req.ExecutionID, RequestID: req.RequestID, SessionID: req.SessionID,
		Question: req.Question, ImageID: req.ImageID, Retry: req.Retry, DocumentScope: req.DocumentScope,
	}
	if input.SessionID == "" && !input.Retry {
		input.Title = sessionapp.DeriveTitle(req.Question)
	}
	return service.store.PrepareTurn(ctx, userName, input, prepared, func(owner, id string) error {
		file, _, err := chatimage.Open(owner, id)
		if err == nil {
			_ = file.Close()
		}
		return err
	})
}

func (service *Service) saveAutoReply(ctx context.Context, userName, content string, status chat.TurnStatus, turn *model.ChatTurn, conversation *model.Session) error {
	return service.store.SaveReply(ctx, userName, content, status, turn, conversation)
}

func (service *Service) failAutoTurn(ctx context.Context, turn *model.ChatTurn, message string) error {
	return service.store.FailTurn(ctx, turn, message)
}

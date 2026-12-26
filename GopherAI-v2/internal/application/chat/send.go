package chat

import (
	"GopherAI/common/chatimage"
	"GopherAI/config"
	agentruntime "GopherAI/internal/agent/runtime"
	sessionapp "GopherAI/internal/application/session"
	mysqlstore "GopherAI/internal/data/mysql"
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"GopherAI/utils"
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
	ExecutionID   string                           `json:"executionId"`
	ModelType     string                           `json:"modelType"`
	RequestID     string                           `json:"requestId"`
	SessionID     string                           `json:"sessionId"`
	Question      string                           `json:"question"`
	ImageID       string                           `json:"imageId"`
	Retry         bool                             `json:"retry"`
	DocumentScope *mysqlstore.DocumentScopeRequest `json:"documentScope"`
}

func (service *Service) SendAuto(ctx context.Context, userName string, req AutoRequest, start func(AutoResult) error, delta func(string) error, step func(model.ToolStep) error, progress func(Progress) error) (AutoResult, error) {
	req.Question = strings.TrimSpace(req.Question)
	if req.ModelType != "auto" || !utils.IsUUID(req.RequestID) || req.Question == "" || utf8.RuneCountInString(req.Question) > 10000 ||
		(req.ExecutionID != "" && !utils.IsUUID(req.ExecutionID)) || (req.SessionID != "" && !utils.IsUUID(req.SessionID)) || (req.ImageID != "" && !utils.IsUUID(req.ImageID)) ||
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
	generation, registered := service.generations.Register(ctx, key)
	if !registered {
		return service.GetAutoResult(ctx, userName, req.RequestID)
	}
	defer service.generations.Release(generation)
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
	update := func(stage, input, message string) error {
		event, changed, err := generation.Advance(stage, input, message)
		if err != nil || !changed || progress == nil {
			return err
		}
		if err := startStream(); err != nil {
			return err
		}
		return progress(event)
	}
	// 工具步骤随轮次状态一起保存。流式回复在第一条步骤之前发送 start。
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
			return delta(text)
		}
	}
	err = update("preparing", "", "正在准备回答")
	if err == nil {
		result.Content, err = service.generateTurn(generation.Context(), req, question, prepared, &turn,
			agentruntime.EventSink{Plan: func(kind string, p *chat.Plan) error {
				if err := generation.UpdatePlan(p); err != nil {
					return err
				}
				if progress == nil {
					return nil
				}
				if err := startStream(); err != nil {
					return err
				}
				return progress(Progress{RequestID: req.RequestID, ExecutionID: req.ExecutionID, Type: kind, Status: "running", StepID: "plan-" + strconv.Itoa(p.Sequence), Message: "正在处理任务", Plan: p})
			}, Progress: update, Step: recordStep, Delta: sendDelta})
	}
	finalizing = true
	if !service.finalizeTurn(ctx, generation, &turn, &conversation, &result, err, question.ImageID != "") {
		return AutoResult{}, ErrUnconfirmed
	}
	return result, nil
}

func (service *Service) prepareAutoTurn(ctx context.Context, userName string, req AutoRequest, prepared *PreparedTurn) (model.ChatTurn, model.Message, bool, error) {
	input := mysqlstore.PrepareTurnInput{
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

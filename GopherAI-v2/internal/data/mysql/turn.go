package mysql

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"context"
	"database/sql"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PrepareTurnInput = chat.PrepareTurnInput

type PreparedTurn = model.PreparedTurn

func findTurn(db *gorm.DB, userName, requestID string) (model.ChatTurn, error) {
	var turn model.ChatTurn
	err := db.Where("user_name = ? AND request_id = ?", userName, requestID).Take(&turn).Error
	return turn, err
}

func (s *ChatStore) ReadTurn(ctx context.Context, userName, requestID string) (model.ChatTurn, error) {
	t, e := findTurn(metrics.GroupQueries(s.db.WithContext(ctx), metrics.DBTurn), userName, requestID)
	return t, classifyStorageError(e)
}

func (s *ChatStore) PrepareTurn(ctx context.Context, userName string, req PrepareTurnInput, prepared *PreparedTurn, imageExists func(string, string) error) (model.ChatTurn, model.Message, bool, error) {
	var turn model.ChatTurn
	var question model.Message
	var run bool
	db := metrics.GroupQueries(s.db.WithContext(ctx), metrics.DBTurn)
	sessionID := req.SessionID
	// 指定会话时只在持锁后读取问答。未指定时先定位既有请求，避免重复建会话。
	if sessionID == "" {
		var existing model.ChatTurn
		err := db.Select("session_id").Where("user_name = ? AND request_id = ?", userName, req.RequestID).Take(&existing).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return turn, question, false, err
		}
		sessionID = existing.SessionID
		if req.Retry && sessionID == "" {
			return turn, question, false, chat.ErrRetryNotFound
		}
	}
	documents := &prepared.Documents
	err := db.Transaction(func(tx *gorm.DB) error {
		var conversation model.Session
		newSession := sessionID == ""
		if newSession {
			sessionID = uuid.NewString()
			title := req.Title
			conversation = model.Session{ID: sessionID, UserName: userName, Title: title, HistoryVersion: 1, DocumentMode: allDocuments}
			if err := tx.Create(&conversation).Error; err != nil {
				return err
			}
		} else {
			if err := metrics.GroupQueries(tx, metrics.DBOwnership).Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id = ? AND user_name = ?", sessionID, userName).Take(&conversation).Error; err != nil {
				return err
			}
		}
		if !newSession {
			var err error
			turn, err = findTurn(tx, userName, req.RequestID)
			if err == nil {
				if turn.SessionID != sessionID {
					return chat.ErrTurnConflict
				}
				if err := tx.Take(&question, turn.UserMessageID).Error; err != nil {
					return err
				}
				if question.Content != req.Question || question.ImageID != req.ImageID {
					return chat.ErrTurnConflict
				}
				if !req.Retry || turn.ExecutionID == req.ExecutionID {
					return nil
				}
				// A delayed retry must not replace a newer failure, even if its status looks identical.
				if req.ExpectedExecutionID == nil || *req.ExpectedExecutionID != turn.ExecutionID {
					return chat.ErrExecutionConflict
				}
				if turn.Status != model.ChatFailed && turn.Status != model.ChatStopped {
					return nil
				}
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if req.Retry && turn.RequestID == "" {
				return chat.ErrRetryNotFound
			}
			var active []model.ChatTurn
			if err := tx.Select("request_id,execution_id,lease_token").Where("session_id=? AND status=?", sessionID, model.ChatProcessing).Find(&active).Error; err != nil {
				return err
			}
			for _, old := range active {
				ok, err := recoverLocked(tx, &conversation, old, false)
				if err != nil {
					return err
				}
				if !ok {
					return chat.ErrSessionBusy
				}
			}
		}
		owner, err := AccountID(tx, userName, true)
		if err != nil {
			return err
		}
		// 在账号锁内用同一个读视图检查重复请求和有效租约。
		// 重复首发必须先回滚临时会话，再由应用层核对问题和图片。
		var slots struct {
			Duplicate bool
			Live      int
		}
		if err := tx.Model(&model.ChatTurn{}).
			Select("COUNT(*) AS live, EXISTS(SELECT 1 FROM chat_turns WHERE user_name=? AND request_id=?) AS duplicate", userName, req.RequestID).
			Where("user_name=? AND status=? AND lease_until>UTC_TIMESTAMP(3)", userName, model.ChatProcessing).
			Scan(&slots).Error; err != nil {
			return err
		}
		if turn.RequestID == "" && slots.Duplicate {
			return chat.ErrDuplicateTurn
		}
		limit := s.maxTurns
		if limit <= 0 {
			limit = 3
		}
		if slots.Live >= limit {
			return chat.ErrAccountBusy
		}
		// The session is locked above or was inserted in this transaction.
		if !newSession {
			conversation.HistoryVersion++
			changes := map[string]any{"history_version": conversation.HistoryVersion}
			if turn.RequestID == "" {
				conversation.UpdatedAt = time.Now().Truncate(time.Millisecond)
				changes["updated_at"] = conversation.UpdatedAt
			}
			if err := tx.Model(&conversation).UpdateColumns(changes).Error; err != nil {
				return err
			}
		}
		version := conversation.HistoryVersion
		documents.Owner, documents.Mode = owner, conversation.DocumentMode
		if turn.RequestID == "" {
			var selected []uint
			if req.DocumentScope != nil {
				selected, err = saveDocumentScope(tx, &conversation, owner, *req.DocumentScope, true)
				if err != nil {
					return err
				}
				documents.Mode = conversation.DocumentMode
			}
			if !newSession && req.ExpectedScopeVersion != nil && *req.ExpectedScopeVersion != conversation.DocumentScopeVersion {
				return &ScopeConflict{conversation.DocumentScopeVersion}
			}
			documents.IDs, err = activeDocumentIDs(tx, owner, conversation, nil)
			if err != nil {
				return err
			}
			// A first send must pin the whole normalized selection before attaching an image.
			if len(selected) != 0 && !slices.Equal(selected, documents.IDs) {
				return ErrInvalidDocumentScope
			}
			if !newSession && req.ExpectedScopeVersion != nil && !matchesScope(conversation.DocumentMode, documents.IDs, req.ExpectedSelectedDocumentIDs) {
				return &ScopeConflict{conversation.DocumentScopeVersion}
			}
			question = model.Message{SessionID: sessionID, UserName: userName, IsUser: true, Content: req.Question, ImageID: req.ImageID}
			if req.ImageID != "" {
				question.ImageDimensions, err = attachChatImage(metrics.GroupQueries(tx, metrics.DBImage), userName, req.ImageID, imageExists)
				if errors.Is(err, os.ErrNotExist) {
					return chat.ErrImageNotFound
				}
				if err != nil {
					return err
				}
			}
			if err := tx.Create(&question).Error; err != nil {
				return err
			}
			turn = model.ChatTurn{
				UserName: userName, RequestID: req.RequestID, SessionID: sessionID,
				UserMessageID: question.ID, Status: model.ChatProcessing, HistoryVersion: version, ExecutionID: req.ExecutionID,
				DocumentMode: documents.Mode, DocumentIDs: documents.IDs,
				// 快照在模型调用前写入；这里先标记为尚未建立，便于重新生成时补建。
				MemorySnapshotVersion: chat.MemorySnapshotPending,
			}
			if err := tx.Create(&turn).Error; err != nil {
				return err
			}
		} else {
			documents.Mode = turn.DocumentMode
			documents.IDs, err = activeDocumentIDs(tx, owner, conversation, &turn)
			if err != nil {
				return err
			}
			if turn.ReplyID != nil {
				if err := tx.Where("id = ? AND session_id = ?", *turn.ReplyID, turn.SessionID).Delete(&model.Message{}).Error; err != nil {
					return err
				}
				turn.ReplyID = nil
			}
			turn.TaskPlan = nil
			turn.ExecutionMetrics = nil
			turn.ExecutionID = req.ExecutionID
			turn.Status = model.ChatProcessing
			turn.ErrorMessage = ""
			if err := tx.Model(&turn).Updates(map[string]any{"status": turn.Status, "error_message": "", "history_version": version, "execution_id": turn.ExecutionID, "reply_id": nil, "steps": nil, "task_plan": nil, "execution_metrics": nil}).Error; err != nil {
				return err
			}
		}
		if err := claimTurn(tx, &turn, req.WorkerID); err != nil {
			return err
		}
		prepared.Session, prepared.NewSession = conversation, newSession
		run = true
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return turn, question, run, classifyStorageError(classifyTurnWriteError(err))
}

func (s *ChatStore) SaveReply(ctx context.Context, userName, content string, status chat.TurnStatus, turn *model.ChatTurn, conversation *model.Session) error {
	return s.saveTransaction(ctx, func(tx *gorm.DB, timing *saveTiming) error {
		row := tx.Model(&model.Session{}).Where("id = ?", turn.SessionID)
		if err := row.UpdateColumns(map[string]any{
			"history_version": gorm.Expr("history_version + 1"),
			"updated_at":      time.Now(),
		}).Error; err != nil {
			return err
		}
		timing.next(&timing.SessionRead)
		if err := metrics.GroupQueries(tx, metrics.DBTitle).Select("title", "updated_at", "history_version").
			Where("id = ?", turn.SessionID).Take(conversation).Error; err != nil {
			return err
		}
		turn.HistoryVersion = conversation.HistoryVersion
		if strings.TrimSpace(content) != "" {
			timing.next(&timing.Message)
			reply := model.Message{SessionID: turn.SessionID, UserName: userName, Content: content}
			if err := tx.Create(&reply).Error; err != nil {
				return err
			}
			turn.ReplyID = &reply.ID
		}
		timing.next(&timing.Turn)
		turn.Status = status
		owned := activeTurn(tx, turnLease(turn))
		if status != chat.Stopped {
			owned = owned.Where("stop_requested_at IS NULL")
		}
		stored := *turn
		clearLease(&stored)
		update := owned.
			Select("WorkerID", "LeaseToken", "LeaseUntil", "HeartbeatAt", "StopRequestedAt", "ReplyID", "Status", "Citations", "ContextDocumentIDs", "TrackedDocuments", "PromptTokens", "Steps", "TaskPlan", "ExecutionMetrics", "UpdatedAt", "HistoryVersion").Updates(&stored)
		return checkTurnUpdate(update)
	})
}

func (s *ChatStore) FailTurn(ctx context.Context, turn *model.ChatTurn, message string) error {
	turn.Status = model.ChatFailed
	turn.ErrorMessage = message
	return s.saveTransaction(ctx, func(tx *gorm.DB, timing *saveTiming) error {
		version, err := advanceHistoryVersion(tx, turn.SessionID, timing)
		if err != nil {
			return err
		}
		timing.next(&timing.Turn)
		turn.HistoryVersion = version
		owned := activeTurn(tx, turnLease(turn)).Where("stop_requested_at IS NULL")
		stored := *turn
		clearLease(&stored)
		update := owned.
			Select("WorkerID", "LeaseToken", "LeaseUntil", "HeartbeatAt", "StopRequestedAt", "Status", "ErrorMessage", "ErrorCode", "Steps", "TaskPlan", "ExecutionMetrics", "HistoryVersion").Updates(&stored)
		return checkTurnUpdate(update)
	})
}

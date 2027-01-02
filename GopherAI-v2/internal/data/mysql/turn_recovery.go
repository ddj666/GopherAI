package mysql

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"context"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

func expired(db *gorm.DB, legacy bool) *gorm.DB {
	q := db.Model(&model.ChatTurn{}).Where("status=?", model.ChatProcessing)
	if legacy {
		return q.Where("lease_until IS NULL AND COALESCE(lease_token,'')=''")
	}
	return q.Where("lease_until<=UTC_TIMESTAMP(3)")
}

// recoverLocked requires the session lock. Revalidate every candidate
// after acquiring it, also when the same worker renews or retries.
func recoverLocked(tx *gorm.DB, session *model.Session, old model.ChatTurn, legacy bool) (bool, error) {
	var current model.ChatTurn
	r := expired(tx, legacy).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_name=? AND session_id=? AND request_id=? AND execution_id=? AND COALESCE(lease_token,'')=?",
			session.UserName, session.ID, old.RequestID, old.ExecutionID, old.LeaseToken).Limit(1).Find(&current)
	if r.Error != nil || r.RowsAffected == 0 {
		return false, r.Error
	}
	version, err := AdvanceHistoryVersion(tx, session.ID)
	if err != nil {
		return false, err
	}
	session.HistoryVersion = version
	current.HistoryVersion = version
	current.Status = model.ChatFailed
	current.ErrorCode = chat.GenerationInterrupted
	current.ErrorMessage = "回答生成中断，请重新生成。"
	terminal := "failed"
	if current.StopRequestedAt != nil {
		current.Status = model.ChatStopped
		current.ErrorCode = ""
		current.ErrorMessage = ""
		terminal = "canceled"
	}
	current.TaskPlan = current.VisiblePlan()
	current.TaskPlan.Finish(terminal)
	clearLease(&current)
	r = tx.Model(&current).Select("Status", "HistoryVersion", "ErrorCode", "ErrorMessage", "WorkerID", "LeaseToken", "LeaseUntil", "HeartbeatAt", "StopRequestedAt", "TaskPlan", "UpdatedAt").Updates(&current)
	if r.Error != nil {
		return false, r.Error
	}
	if r.RowsAffected != 1 {
		return false, chat.ErrTurnConflict
	}
	return true, nil
}

func (s *ChatStore) RecoverTurns(ctx context.Context, legacy bool) (int, error) {
	var rows []model.ChatTurn
	if err := expired(s.db.WithContext(ctx), legacy).Where("EXISTS (SELECT 1 FROM sessions s WHERE s.id=chat_turns.session_id AND s.user_name=chat_turns.user_name AND s.deleted_at IS NULL)").Select("user_name,session_id,request_id,execution_id,lease_token").Order("lease_until,session_id,request_id").Limit(50).Find(&rows).Error; err != nil {
		return 0, err
	}
	count := 0
	var failures []error
	for _, old := range rows {
		if ctx.Err() != nil {
			return count, ctx.Err()
		}
		op, end := context.WithTimeout(ctx, 3*time.Second)
		var changed bool
		err := s.db.WithContext(op).Transaction(func(tx *gorm.DB) error {
			var session model.Session
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND user_name=?", old.SessionID, old.UserName).Take(&session).Error; err != nil {
				return err
			}
			var err error
			changed, err = recoverLocked(tx, &session, old, legacy)
			return err
		})
		end()
		if err != nil {
			failures = append(failures, err)
		} else if changed {
			count++
		}
	}
	return count, errors.Join(failures...)
}

package mysql

import (
	"context"
	"database/sql"
	"errors"

	"GopherAI/common/metrics"
	"GopherAI/internal/domain/chat"
	"GopherAI/model"
	"gorm.io/gorm"
)

type TurnResultSnapshot = model.TurnResultSnapshot

// Keep the full turn (including memory and lease state) for execution paths.
// This projection is only consumed by GetAutoResult and VisiblePlan.
func findTurnForResult(db *gorm.DB, owner, id string) (model.ChatTurn, error) {
	return findTurn(db.Select("user_name", "request_id", "execution_id", "session_id",
		"user_message_id", "reply_id", "status", "error_message", "error_code",
		"sources", "citations", "steps", "task_plan"), owner, id)
}

// Only a missing turn is a missing request. All related rows belong to the same read view.
func (s *ChatStore) ReadTurnResult(ctx context.Context, owner, id string) (TurnResultSnapshot, error) {
	var result TurnResultSnapshot
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		db := metrics.GroupQueries(tx, metrics.DBTurn)
		turn, err := findTurnForResult(db, owner, id)
		if err != nil {
			return err
		}
		result.Turn = turn
		if turn.Status == chat.Completed && turn.ReplyID == nil || turn.Status == chat.Processing && turn.ReplyID != nil {
			return chat.ErrResultInconsistent
		}
		if err := metrics.GroupQueries(tx, metrics.DBTitle).Select("id", "user_name", "title", "created_at", "updated_at").
			Where("id=? AND user_name=?", turn.SessionID, owner).Take(&result.Session).Error; err != nil {
			return relatedRowError(err)
		}
		read := func(message *model.Message, mid uint, isUser bool) error {
			fields := []string{"id", "session_id", "user_name", "is_user", "content"}
			if isUser {
				fields = append(fields, "image_id", "image_width", "image_height")
			}
			return relatedRowError(db.Select(fields).Where("id=? AND session_id=? AND user_name=? AND is_user=?", mid, turn.SessionID, owner, isUser).Take(message).Error)
		}
		if err := read(&result.Question, turn.UserMessageID, true); err != nil {
			return err
		}
		if turn.ReplyID != nil {
			result.Reply = &model.Message{}
			return read(result.Reply, *turn.ReplyID, false)
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return TurnResultSnapshot{}, classifyStorageError(err)
	}
	return result, nil
}

func relatedRowError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return chat.ErrResultInconsistent
	}
	return err
}

// ReadExecution uses a single owner-scoped read. Result polling never loads this column.
func (s *ChatStore) ReadExecution(ctx context.Context, owner, id string) (model.ChatTurn, error) {
	db := metrics.GroupQueries(s.db.WithContext(ctx), metrics.DBTurn)
	turn, err := findTurn(db.Select("execution_id", "status", "execution_metrics"), owner, id)
	return turn, classifyStorageError(err)
}

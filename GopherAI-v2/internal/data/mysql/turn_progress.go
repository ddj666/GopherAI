package mysql

import (
	"context"

	"GopherAI/common/metrics"
	"GopherAI/model"
)

// ReadProgress deliberately excludes transcript, model state and document snapshots.
func (s *ChatStore) ReadProgress(ctx context.Context, owner, request string) (model.ChatTurn, error) {
	var row model.ChatTurn
	err := metrics.GroupQueries(s.db.WithContext(ctx), metrics.DBTurn).
		Select("request_id,execution_id,session_id,user_message_id,status,stop_requested_at").
		Where("user_name=? AND request_id=?", owner, request).Take(&row).Error
	return row, classifyStorageError(err)
}

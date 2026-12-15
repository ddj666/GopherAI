package mysql

import (
	"context"
	"errors"
	"slices"

	"GopherAI/common/metrics"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/memory"
	"GopherAI/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SaveTurnMemorySnapshot 保存本轮实际注入模型的结构化记忆，并返回其中已经失效的逻辑事项。
// 写入前在同一事务里核对会话记忆版本：期间用户删除记忆时，先把对应条目从快照里移除，
// 调用方据此同步本轮上下文，保证发送给模型的内容与保存的快照一致。
// 只在用户、请求编号、执行编号一致且仍处于处理中状态时写入，避免旧任务覆盖重新生成后的记录。
func (s *ChatStore) SaveTurnMemorySnapshot(ctx context.Context, turn *model.ChatTurn, snapshot string, version int, revision uint64, groups []string) ([]string, error) {
	return s.prepareTurnMemory(ctx, turn, snapshot, version, revision, groups, true)
}

// CheckTurnMemory 重新生成时只核对本轮记忆，不改写历史快照。
func (s *ChatStore) CheckTurnMemory(ctx context.Context, turn *model.ChatTurn, revision uint64, groups []string) ([]string, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	return s.prepareTurnMemory(ctx, turn, "", 0, revision, groups, false)
}

func (s *ChatStore) prepareTurnMemory(ctx context.Context, turn *model.ChatTurn, snapshot string, version int, revision uint64, groups []string, persist bool) ([]string, error) {
	var removed []string
	err := metrics.GroupQueries(s.db.WithContext(ctx), metrics.DBMemory).Transaction(func(tx *gorm.DB) error {
		// 与删除记忆使用相同的锁定顺序：先会话、后问答记录。
		var session model.Session
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("memory_revision").
			Where("id = ? AND user_name = ?", turn.SessionID, turn.UserName).Take(&session).Error; err != nil {
			return err
		}
		if session.MemoryRevision != revision {
			states, err := memoryGroupStates(tx, turn.UserName, turn.SessionID, groups)
			if err != nil {
				return err
			}
			for _, group := range groups {
				if states[group] != memory.StatusActive {
					removed = append(removed, group)
				}
			}
			if persist && len(removed) > 0 {
				filtered, changed, err := memory.FilterSnapshot(snapshot, func(group string, _ uint) bool {
					return slices.Contains(removed, group)
				})
				if err != nil {
					return err
				}
				if changed {
					snapshot = filtered
				}
			}
		}
		if !persist {
			return nil
		}
		update := metrics.GroupQueries(tx, metrics.DBTurn).Model(&model.ChatTurn{}).
			Where("user_name = ? AND request_id = ? AND execution_id = ? AND status = ?",
				turn.UserName, turn.RequestID, turn.ExecutionID, model.ChatProcessing).
			UpdateColumns(map[string]any{"memory_snapshot": snapshot, "memory_snapshot_version": version})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			// 第一次写入可能已经成功但客户端没收到确认：快照一致且仍在处理中时视为成功，
			// 不能仅凭影响行数判定冲突。
			var current model.ChatTurn
			err := tx.Select("status", "memory_snapshot", "memory_snapshot_version").
				Where("user_name = ? AND request_id = ? AND execution_id = ?", turn.UserName, turn.RequestID, turn.ExecutionID).
				Take(&current).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return chat.ErrTurnConflict
			}
			if err != nil {
				return err
			}
			if current.Status != model.ChatProcessing || current.MemorySnapshot != snapshot || current.MemorySnapshotVersion != version {
				return chat.ErrTurnConflict
			}
		}
		turn.MemorySnapshot, turn.MemorySnapshotVersion = snapshot, version
		return nil
	})
	if err != nil {
		// 驱动错误在数据层转换，应用层只看公共存储错误。
		return nil, classifyStorageError(err)
	}
	return removed, nil
}

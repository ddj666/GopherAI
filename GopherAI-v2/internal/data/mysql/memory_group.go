package mysql

import (
	"context"
	"errors"

	"GopherAI/internal/domain/memory"
	"GopherAI/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 迁移一次处理一组会话，单个会话在自己的事务里完成。
const memoryGroupSessionBatch = 50

type memorySessionRow struct {
	UserName  string
	SessionID string
}

func memorySessionPage(query *gorm.DB, after string) ([]memorySessionRow, error) {
	var sessions []memorySessionRow
	err := query.Model(&model.SessionMemory{}).Select("user_name, session_id").
		Where("session_id > ?", after).Group("session_id, user_name").Order("session_id ASC").
		Limit(memoryGroupSessionBatch).Scan(&sessions).Error
	return sessions, err
}

// BackfillMemoryGroups 为升级前的记忆补充逻辑编号，可重复执行。
// 迁移按会话进行：同一会话的所有分组在同一个事务里提交，中途退出时整体回滚，
// 重新启动后从尚未完成的会话继续，进程内存里的临时映射不再决定编号归属。
func BackfillMemoryGroups(ctx context.Context, db *gorm.DB) error {
	var lastSession string
	for {
		missing := db.WithContext(ctx).Where("memory_group_id = '' OR memory_group_id IS NULL")
		sessions, err := memorySessionPage(missing, lastSession)
		if err != nil {
			return err
		}
		if len(sessions) == 0 {
			return nil
		}
		lastSession = sessions[len(sessions)-1].SessionID
		for _, session := range sessions {
			if err := migrateMemoryGroups(ctx, db, session.UserName, session.SessionID); err != nil {
				return err
			}
		}
	}
}

// migrateMemoryGroups 在单个会话事务里补齐逻辑编号。
// 读取该会话完整的相关历史，按名称和删除边界分组后只更新缺少编号的记录，
// 已有编号保持不变；同一会话被并发修改时事务整体回滚，下次启动重新处理。
func migrateMemoryGroups(ctx context.Context, db *gorm.DB, owner, sessionID string) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		keys, byKey, err := loadLockedMemoryGroups(tx, owner, sessionID)
		if err != nil {
			return err
		}
		updates := make(map[string][]uint)
		for _, key := range keys {
			planned := memory.AssignGroups(byKey[key])
			for i, record := range planned {
				if byKey[key][i].GroupID == record.GroupID {
					continue
				}
				updates[record.GroupID] = append(updates[record.GroupID], record.ID)
			}
		}
		for group, ids := range updates {
			if err := tx.Model(&model.SessionMemory{}).Where("id IN ?", ids).
				UpdateColumn("memory_group_id", group).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// Both maintenance paths lock the session before reading the ordered records.
func loadLockedMemoryGroups(tx *gorm.DB, owner, sessionID string) ([]string, map[string][]memory.Record, error) {
	// 会话可能已经被删除：孤儿记录仍然需要迁移，只是没有可锁的会话行。
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND user_name = ?", sessionID, owner).Take(&model.Session{}).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, err
	}
	var rows []model.SessionMemory
	if err := tx.Select("id", "memory_key", "memory_group_id", "status").
		Where("session_id = ? AND user_name = ?", sessionID, owner).
		Order("id ASC").Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	keys := make([]string, 0, len(rows))
	byKey := make(map[string][]memory.Record, len(rows))
	for _, row := range rows {
		key := memory.Key(row.MemoryKey)
		if _, ok := byKey[key]; !ok {
			keys = append(keys, key)
		}
		byKey[key] = append(byKey[key], memory.Record{ID: row.ID, GroupID: row.MemoryGroupID, Status: row.Status})
	}
	return keys, byKey, nil
}

package mysql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"GopherAI/internal/domain/memory"
	"GopherAI/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MemoryGroupReport 是一次历史逻辑编号检查或修复的统计结果。
type MemoryGroupReport struct {
	Sessions        int
	PendingSessions int
	MissingRecords  int
	ConflictGroups  int
	RemappedGroups  int
	SnapshotRows    int
	Unresolved      int
}

// CheckMemoryGroups 只统计需要整理的历史编号，不修改任何数据。
func CheckMemoryGroups(ctx context.Context, db *gorm.DB) (MemoryGroupReport, error) {
	return repairMemoryGroups(ctx, db, false)
}

// RepairMemoryGroups 补齐缺失的逻辑编号，修复能够明确判断的错误关联，并同步改写
// 受影响的历史快照。无法可靠判断的记录保持原样，只进入统计。
func RepairMemoryGroups(ctx context.Context, db *gorm.DB) (MemoryGroupReport, error) {
	return repairMemoryGroups(ctx, db, true)
}

func repairMemoryGroups(ctx context.Context, db *gorm.DB, apply bool) (MemoryGroupReport, error) {
	var report MemoryGroupReport
	var lastSession string
	for {
		var sessions []struct {
			UserName  string
			SessionID string
		}
		err := db.WithContext(ctx).Model(&model.SessionMemory{}).
			Select("user_name, session_id").
			Where("session_id > ?", lastSession).
			Group("session_id, user_name").Order("session_id ASC").
			Limit(memoryGroupSessionBatch).Scan(&sessions).Error
		if err != nil {
			return report, err
		}
		if len(sessions) == 0 {
			return report, nil
		}
		lastSession = sessions[len(sessions)-1].SessionID
		for _, session := range sessions {
			if err := repairSessionMemoryGroups(ctx, db, session.UserName, session.SessionID, apply, &report); err != nil {
				return report, err
			}
		}
	}
}

// repairSessionMemoryGroups 在单个会话事务里规划并应用编号修复。
// 应用时先更新记忆编号再改写快照，两者在同一事务里提交，避免记忆表和快照出现不一致。
func repairSessionMemoryGroups(ctx context.Context, db *gorm.DB, owner, sessionID string, apply bool, report *MemoryGroupReport) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 与正常写入保持相同的锁定顺序：先锁定会话，再修改记忆和快照，
		// 避免批量修复与用户操作互相覆盖。会话已被删除时仍然处理孤儿记录。
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_name = ?", sessionID, owner).Take(&model.Session{}).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var rows []model.SessionMemory
		if err := tx.Select("id", "memory_key", "memory_group_id", "status").
			Where("session_id = ? AND user_name = ?", sessionID, owner).
			Order("id ASC").Find(&rows).Error; err != nil {
			return err
		}
		report.Sessions++
		keys := make([]string, 0, len(rows))
		byKey := make(map[string][]memory.Record, len(rows))
		for _, row := range rows {
			key := memory.Key(row.MemoryKey)
			if _, ok := byKey[key]; !ok {
				keys = append(keys, key)
			}
			byKey[key] = append(byKey[key], memory.Record{ID: row.ID, GroupID: row.MemoryGroupID, Status: row.Status})
		}
		// 快照按编号改写，跨事项共用或清理任务仍在引用的编号不能参与合并。
		protected := make(map[string]bool)
		owners := make(map[string]string)
		for key, records := range byKey {
			for _, r := range records {
				if r.GroupID == "" {
					continue
				}
				if prev, ok := owners[r.GroupID]; ok && prev != key {
					protected[r.GroupID] = true
				}
				owners[r.GroupID] = key
			}
		}
		var jobs []string
		if err := tx.Model(&model.MemorySnapshotCleanupJob{}).Where("session_id = ? AND user_name = ?", sessionID, owner).Pluck("memory_group_id", &jobs).Error; err != nil {
			return err
		}
		for _, id := range jobs {
			protected[id] = true
		}
		assign := make(map[uint]string, len(rows))
		remap := make(map[string]string)
		for _, key := range keys {
			plan := memory.PlanGroups(byKey[key])
			report.MissingRecords += plan.Missing
			report.ConflictGroups += plan.Conflicts
			report.Unresolved += plan.Unresolved
			blocked := false
			for from, to := range plan.Remap {
				blocked = blocked || protected[from] || protected[to]
			}
			for _, to := range plan.Assign {
				blocked = blocked || protected[to]
			}
			if blocked {
				report.Unresolved++
				continue
			}
			for id, group := range plan.Assign {
				assign[id] = group
			}
			for from, to := range plan.Remap {
				remap[from] = to
			}
		}
		if len(assign) > 0 || len(remap) > 0 {
			report.PendingSessions++
		}
		report.RemappedGroups += len(remap)
		if err := rewriteGroupSnapshots(tx, owner, sessionID, remap, apply, report); err != nil {
			return err
		}
		if !apply {
			return nil
		}
		grouped := make(map[string][]uint, len(assign))
		for id, group := range assign {
			grouped[group] = append(grouped[group], id)
		}
		for group, ids := range grouped {
			if err := tx.Model(&model.SessionMemory{}).
				Where("session_id = ? AND user_name = ? AND id IN ?", sessionID, owner, ids).
				UpdateColumn("memory_group_id", group).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// rewriteGroupSnapshots 把会话里引用旧逻辑编号的快照按映射改写。
// 只读取包含旧编号的快照，改写后按原文做条件更新，避免覆盖并发生成的回答。
func rewriteGroupSnapshots(tx *gorm.DB, owner, sessionID string, remap map[string]string, apply bool, report *MemoryGroupReport) error {
	if len(remap) == 0 {
		return nil
	}
	conditions := make([]string, 0, len(remap))
	args := []any{owner, sessionID, memory.SnapshotGroups}
	for from := range remap {
		conditions = append(conditions, "memory_snapshot LIKE ?")
		args = append(args, "%"+from+"%")
	}
	var turns []model.ChatTurn
	err := tx.Select("user_name", "request_id", "memory_snapshot").
		Where("user_name = ? AND session_id = ? AND memory_snapshot_version = ? AND ("+strings.Join(conditions, " OR ")+")", args...).
		Find(&turns).Error
	if err != nil {
		return err
	}
	for i := range turns {
		updated, changed, err := memory.RemapSnapshotGroups(turns[i].MemorySnapshot, remap)
		if err != nil {
			return fmt.Errorf("session %s request %s: %w", sessionID, turns[i].RequestID, err)
		}
		if !changed {
			continue
		}
		report.SnapshotRows++
		if !apply {
			continue
		}
		change := tx.Model(&model.ChatTurn{}).
			Where("user_name = ? AND request_id = ? AND memory_snapshot = ?", owner, turns[i].RequestID, turns[i].MemorySnapshot).
			UpdateColumn("memory_snapshot", updated)
		if change.Error != nil {
			return change.Error
		}
		if change.RowsAffected != 1 {
			return fmt.Errorf("session %s request %s: snapshot changed during repair", sessionID, turns[i].RequestID)
		}
	}
	return nil
}

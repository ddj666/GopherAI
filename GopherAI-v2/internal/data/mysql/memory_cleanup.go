package mysql

import (
	"context"
	"errors"
	"fmt"
	"time"

	"GopherAI/internal/domain/memory"
	"GopherAI/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// cleanupLease 是任务执行权有效期，每处理完一批重新计时。
const cleanupLease = 60 * time.Second

// ErrCleanupLeaseLost 表示任务已被其他实例接管或执行权过期，本次结果不再写入。
var ErrCleanupLeaseLost = errors.New("memory snapshot cleanup lease lost")

// enqueueSnapshotCleanup 在删除记忆的同一事务里创建清理任务。
// 任务写入失败会让整个删除事务回滚，成功删除的事项必然有对应的后续清理任务。
func enqueueSnapshotCleanup(tx *gorm.DB, owner, sessionID, groupID string) error {
	job := model.MemorySnapshotCleanupJob{
		UserName: owner, SessionID: sessionID, MemoryGroupID: groupID,
		Status: memory.CleanupPending, NextAttemptAt: time.Now(),
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&job).Error
}

// ClaimCleanupJob 领取一个到期任务并在同一事务里取得执行权。
// 多个实例同时扫描时由 SKIP LOCKED 保证同一个任务只会被一个实例领取；
// 执行期间退出的实例，其执行权过期后任务会被重新领取。
func (s *MemoryStore) ClaimCleanupJob(ctx context.Context) (model.MemorySnapshotCleanupJob, bool, error) {
	var job model.MemorySnapshotCleanupJob
	found := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("(status IN ? AND next_attempt_at <= ?) OR (status = ? AND lease_until IS NOT NULL AND lease_until <= ?)",
				[]string{memory.CleanupPending, memory.CleanupRetry}, now, memory.CleanupRunning, now).
			Order("id ASC").Take(&job).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		token := uuid.NewString()
		lease := now.Add(cleanupLease)
		if err := tx.Model(&model.MemorySnapshotCleanupJob{}).Where("id = ?", job.ID).
			UpdateColumns(map[string]any{
				"status": memory.CleanupRunning, "lease_token": token, "lease_until": lease,
			}).Error; err != nil {
			return err
		}
		job.Status, job.LeaseToken, job.LeaseUntil = memory.CleanupRunning, token, &lease
		found = true
		return nil
	})
	return job, found, err
}

// CleanupSnapshotBatch 清理一批历史快照并提交进度。
// 读取、快照改写和游标推进在同一个事务里完成；执行权失效、SQL 失败或快照被并发修改时
// 整批回滚，游标保持原位置，下次从同一批继续。
func (s *MemoryStore) CleanupSnapshotBatch(ctx context.Context, job model.MemorySnapshotCleanupJob, batch int) (bool, error) {
	done := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := checkCleanupLease(tx, job)
		if err != nil {
			return err
		}
		var rows []model.ChatTurn
		// 旧快照只记录记忆编号，新快照记录逻辑编号，两个版本在同一批里统一处理。
		if err := tx.Select("request_id", "user_message_id", "memory_snapshot", "memory_snapshot_version").
			Where("user_name = ? AND session_id = ? AND user_message_id > ? AND memory_snapshot_version IN ?",
				current.UserName, current.SessionID, current.Cursor, []int{memory.SnapshotLegacy, memory.SnapshotGroups}).
			Order("user_message_id ASC").Limit(batch).Find(&rows).Error; err != nil {
			return err
		}
		var legacyIDs map[uint]bool
		for i := range rows {
			row := &rows[i]
			if row.MemorySnapshotVersion == memory.SnapshotLegacy && legacyIDs == nil {
				if legacyIDs, err = cleanupMemoryIDs(tx, current); err != nil {
					return err
				}
			}
			cleaned, changed, err := memory.FilterSnapshot(row.MemorySnapshot, func(group string, id uint) bool {
				if group != "" {
					return group == current.MemoryGroupID
				}
				return legacyIDs[id]
			})
			if err != nil {
				return fmt.Errorf("request %s: %w", row.RequestID, err)
			}
			if !changed {
				continue
			}
			change := tx.Model(&model.ChatTurn{}).
				Where("user_name = ? AND request_id = ? AND memory_snapshot = ?", current.UserName, row.RequestID, row.MemorySnapshot).
				UpdateColumn("memory_snapshot", cleaned)
			if change.Error != nil {
				return change.Error
			}
			if change.RowsAffected != 1 {
				return fmt.Errorf("request %s: snapshot changed during cleanup", row.RequestID)
			}
		}
		cursor := current.Cursor
		if len(rows) > 0 {
			cursor = rows[len(rows)-1].UserMessageID
		}
		lease := time.Now().Add(cleanupLease)
		if err := tx.Model(&model.MemorySnapshotCleanupJob{}).
			Where("id = ? AND lease_token = ?", current.ID, current.LeaseToken).
			UpdateColumns(map[string]any{"cursor": cursor, "lease_until": lease}).Error; err != nil {
			return err
		}
		done = len(rows) < batch
		return nil
	})
	return done, err
}

// CompleteCleanupJob 删除已完成的任务记录，释放数据库里的清理入口。
func (s *MemoryStore) CompleteCleanupJob(ctx context.Context, job model.MemorySnapshotCleanupJob) error {
	change := s.db.WithContext(ctx).Where("id = ? AND lease_token = ?", job.ID, job.LeaseToken).
		Delete(&model.MemorySnapshotCleanupJob{})
	if change.Error != nil {
		return change.Error
	}
	if change.RowsAffected == 0 {
		return ErrCleanupLeaseLost
	}
	return nil
}

// FailCleanupJob 记录脱敏原因并安排下一次执行，连续失败按退避时间延长间隔。
func (s *MemoryStore) FailCleanupJob(ctx context.Context, job model.MemorySnapshotCleanupJob, reason string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current model.MemorySnapshotCleanupJob
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND lease_token = ?", job.ID, job.LeaseToken).Take(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrCleanupLeaseLost
		}
		if err != nil {
			return err
		}
		attempts := current.Attempts + 1
		return tx.Model(&model.MemorySnapshotCleanupJob{}).
			Where("id = ? AND lease_token = ?", current.ID, current.LeaseToken).
			UpdateColumns(map[string]any{
				"status": memory.CleanupRetry, "attempts": attempts,
				"next_attempt_at": time.Now().Add(memory.CleanupBackoff(attempts)),
				"lease_token":     "", "lease_until": nil, "last_error": cleanupError(reason),
			}).Error
	})
}

// cleanupMemoryIDs 返回当前逻辑事项下的全部记忆编号。
// 旧格式快照没有逻辑编号，需要先按编号集合识别要清理的条目，一批只查一次。
func cleanupMemoryIDs(tx *gorm.DB, job model.MemorySnapshotCleanupJob) (map[uint]bool, error) {
	var ids []uint
	if err := tx.Model(&model.SessionMemory{}).
		Where("session_id = ? AND user_name = ? AND memory_group_id = ?", job.SessionID, job.UserName, job.MemoryGroupID).
		Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	set := make(map[uint]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

// checkCleanupLease 校验执行权并返回数据库里的最新进度。
// 游标以任务行为准，避免调用方持有旧进度时重复处理已经完成的批次。
func checkCleanupLease(tx *gorm.DB, job model.MemorySnapshotCleanupJob) (model.MemorySnapshotCleanupJob, error) {
	var current model.MemorySnapshotCleanupJob
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&current, job.ID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return current, ErrCleanupLeaseLost
	}
	if err != nil {
		return current, err
	}
	if current.Status != memory.CleanupRunning || current.LeaseToken != job.LeaseToken {
		return current, ErrCleanupLeaseLost
	}
	if current.LeaseUntil == nil || current.LeaseUntil.Before(time.Now()) {
		return current, ErrCleanupLeaseLost
	}
	return current, nil
}

// cleanupError 把错误文本裁剪到任务表字段长度，只保留可定位的信息。
func cleanupError(reason string) string {
	runes := []rune(reason)
	if len(runes) > 256 {
		return string(runes[:256])
	}
	return reason
}

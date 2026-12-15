package mysql

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/domain/memory"
	"GopherAI/model"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrMemorySummaryStale = memory.ErrSummaryStale

func LoadSummary(db *gorm.DB, sessionID, userName string) (model.SessionSummary, error) {
	var summary model.SessionSummary
	err := metrics.GroupQueries(db, metrics.DBSummary).Where("session_id = ? AND user_name = ?", sessionID, userName).Take(&summary).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SessionSummary{}, nil
	}
	return summary, err
}

func saveSummary(db *gorm.DB, summary model.SessionSummary) error {
	return metrics.GroupQueries(db, metrics.DBSummary).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "session_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"up_to_turn", "content", "document_ids", "last_attempt_at", "attempt_revision", "updated_at"}),
	}).Create(&summary).Error
}

// lastPromptTokens 读取本会话最近几条已完成轮次里最大的真实 prompt_tokens，没有记录时返回 0。
// 取最大值而不是最近一条：流式回复取不到用量时会记 0，单点取值会因此漏触发一次压缩。
func LastPromptTokens(db *gorm.DB, sessionID, userName string, samples int) int {
	var turns []model.ChatTurn
	err := metrics.GroupQueries(db, metrics.DBSummary).Select("prompt_tokens").
		Where("session_id = ? AND user_name = ? AND status = ? AND prompt_tokens > 0", sessionID, userName, model.ChatCompleted).
		Order("user_message_id DESC").Limit(samples).Find(&turns).Error
	if err != nil {
		return 0
	}
	best := 0
	for i := range turns {
		if turns[i].PromptTokens > best {
			best = turns[i].PromptTokens
		}
	}
	return best
}

func PrepareMemorySummary(db *gorm.DB, owner, sessionID string, original model.SessionSummary) (memory.Version, []string, error) {
	var version memory.Version
	var keys []string
	err := db.Transaction(func(tx *gorm.DB) error {
		session, err := memorySession(tx, owner, sessionID, false)
		if err != nil {
			return err
		}
		summary, err := LoadSummary(tx, sessionID, owner)
		if err != nil {
			return err
		}
		if summary.UpToTurn != original.UpToTurn || summary.Content != original.Content {
			return ErrMemorySummaryStale
		}
		version = memory.Version{MemoryRevision: session.MemoryRevision, SummaryRevision: session.SummaryRevision}
		return memoryRows(tx, owner, sessionID).
			Where("status IN ?", []string{memoryActive, memoryDeleted}).
			Distinct("memory_key").Order("memory_key ASC").Limit(60).Pluck("memory_key", &keys).Error
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return version, keys, err
}

func SaveStructuredSummary(db *gorm.DB, summary model.SessionSummary, version memory.Version, candidates []memory.Input, mode memory.SummaryMode) error {
	return db.Transaction(func(tx *gorm.DB) error {
		owner, id := summary.UserName, summary.SessionID
		session, err := memorySession(tx, owner, id, true)
		if err != nil {
			return err
		}
		// 记忆或资料范围在任务执行期间发生变化时，放弃这次结果。
		if session.MemoryRevision != version.MemoryRevision || session.SummaryRevision != version.SummaryRevision {
			return ErrMemorySummaryStale
		}
		current, err := LoadSummary(tx, id, owner)
		if err != nil {
			return err
		}
		// 增量更新必须让覆盖位置向前推进；重建允许从较早位置重新建立摘要，
		// 资料范围和版本在写入前已经校验过。
		if mode != memory.SummaryRebuild && current.UpToTurn > summary.UpToTurn {
			return ErrMemorySummaryStale
		}
		if err := ensureSummaryDocuments(tx, owner, summary.DocumentIDs); err != nil {
			return err
		}
		// 新摘要写入成功即清除失败退避。MySQL 严格模式拒绝零值时间写成的
		// '0000-00-00'，因此用 1970 年表示“没有失败记录”，退避判断按时间比较仍然成立。
		summary.LastAttemptAt, summary.AttemptRevision = time.Unix(0, 0).UTC(), 0
		if len(candidates) == 0 {
			return saveSummaryRow(tx, summary)
		}
		memDB := metrics.GroupQueries(tx, metrics.DBMemory)
		active, err := activeMemories(memDB, owner, id)
		if err != nil {
			return err
		}
		count := len(active)
		for _, input := range candidates {
			sourceID := input.SourceMessageID
			var latest model.SessionMemory
			err := memoryRows(tx, owner, id).Where("memory_key = ? AND status IN ?", input.Key, []string{memoryActive, memoryDeleted}).
				Order("id DESC").Take(&latest).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if latest.Status == memoryDeleted || latest.AppliedThrough >= sourceID || (latest.ID == 0 && count >= maxActiveMemories) {
				continue
			}
			var deleted int64
			if err := memoryRows(tx, owner, id).Where("status = ? AND (deleted_digest = ? OR source_message_id = ?)",
				memoryDeleted, memoryDigest(input.Content), sourceID).Count(&deleted).Error; err != nil {
				return err
			}
			if deleted > 0 {
				continue
			}
			documentIDs, err := sourceMemoryDocuments(tx, owner, id, sourceID)
			if errors.Is(err, memory.ErrInvalidMemory) {
				continue
			}
			if err != nil {
				return err
			}
			groupID := memory.NewGroupID()
			if latest.ID != 0 {
				// 自动替代同一决定时继承原逻辑编号，删除标记才对整组生效。
				groupID = latest.MemoryGroupID
				if groupID == "" {
					groupID = memory.NewGroupID()
					if err := memDB.Model(&model.SessionMemory{}).Where("id = ?", latest.ID).
						UpdateColumn("memory_group_id", groupID).Error; err != nil {
						return err
					}
				}
				if err := memDB.Model(&latest).Update("status", memorySuperseded).Error; err != nil {
					return err
				}
			} else {
				count++
			}
			entry := model.SessionMemory{
				UserName: owner, SessionID: id, MemoryKey: input.Key, Kind: input.Kind, Content: input.Content,
				Status: memoryActive, MemoryGroupID: groupID, SourceMessageID: sourceID, AppliedThrough: sourceID, DocumentIDs: documentIDs,
			}
			if err := memDB.Create(&entry).Error; err != nil {
				return err
			}
		}
		return saveSummaryRow(tx, summary)
	})
}

// RecordSummaryAttempt 只记录摘要失败时间和退避所属的摘要版本，
// 保留原摘要正文、依赖资料、覆盖轮次和正文更新时间。
// 这里不校验文档有效性：摘要依赖的资料已被删除时，失败时间仍然要写进数据库。
func RecordSummaryAttempt(db *gorm.DB, owner, sessionID string, version memory.Version, attemptedAt time.Time) error {
	return db.Transaction(func(tx *gorm.DB) error {
		session, err := memorySession(tx, owner, sessionID, true)
		if err != nil {
			return err
		}
		// 资料范围或记忆在任务执行期间发生变化时，这次失败不属于当前范围。
		if session.MemoryRevision != version.MemoryRevision || session.SummaryRevision != version.SummaryRevision {
			return ErrMemorySummaryStale
		}
		change := tx.Model(&model.SessionSummary{}).Where("session_id = ? AND user_name = ?", sessionID, owner).
			UpdateColumns(map[string]any{"last_attempt_at": attemptedAt, "attempt_revision": session.SummaryRevision})
		if change.Error != nil {
			return change.Error
		}
		if change.RowsAffected > 0 {
			return nil
		}
		// 没有原摘要记录时建立一条空的退避记录，摘要正文保持为空。
		return tx.Create(&model.SessionSummary{
			SessionID: sessionID, UserName: owner, LastAttemptAt: attemptedAt, AttemptRevision: session.SummaryRevision,
		}).Error
	})
}

// saveSummaryRow 写入摘要并递增会话的摘要版本，供资料范围变化和后台任务互相校验。
func saveSummaryRow(tx *gorm.DB, summary model.SessionSummary) error {
	if err := saveSummary(tx, summary); err != nil {
		return err
	}
	return tx.Model(&model.Session{}).Where("id = ? AND user_name = ?", summary.SessionID, summary.UserName).
		UpdateColumn("summary_revision", gorm.Expr("summary_revision + 1")).Error
}

// ensureSummaryDocuments 确认摘要引用的资料仍属于当前账号且未被删除。
// 资料已删除时放弃本次结果，下一轮按当前可见范围重建。
func ensureSummaryDocuments(tx *gorm.DB, owner string, ids []uint) error {
	if len(ids) == 0 {
		return nil
	}
	account, err := AccountID(tx, owner, false)
	if err != nil {
		return err
	}
	var count int64
	if err := tx.Model(&model.Document{}).Where("user_id = ? AND id IN ?", account, ids).Count(&count).Error; err != nil {
		return err
	}
	if count != int64(len(ids)) {
		return ErrMemorySummaryStale
	}
	return nil
}

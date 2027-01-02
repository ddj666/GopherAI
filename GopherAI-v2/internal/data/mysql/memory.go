package mysql

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/domain/memory"
	"GopherAI/model"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	memoryActive      = memory.StatusActive
	memorySuperseded  = "superseded"
	memoryDeleted     = memory.StatusDeleted
	maxActiveMemories = 20
)

func memoryDigest(text string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.Join(strings.Fields(text), " "))))
	return hex.EncodeToString(sum[:])
}

func memoryRows(db *gorm.DB, owner, sessionID string) *gorm.DB {
	return metrics.GroupQueries(db, metrics.DBMemory).Model(&model.SessionMemory{}).Where("session_id = ? AND user_name = ?", sessionID, owner)
}

func memorySession(tx *gorm.DB, owner, sessionID string, lock bool) (model.Session, error) {
	var row model.Session
	if lock {
		tx = tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := metrics.GroupQueries(tx, metrics.DBMemory).Select("id", "memory_revision", "summary_revision").Where("id = ? AND user_name = ?", sessionID, owner).Take(&row).Error
	return row, err
}

// List 返回会话当前有效的事项；会话不属于该账号时返回错误。
func (s *MemoryStore) List(ctx context.Context, owner, sessionID string) ([]model.SessionMemory, error) {
	db := s.db.WithContext(ctx)
	if _, err := memorySession(db, owner, sessionID, false); err != nil {
		return nil, err
	}
	return activeMemories(db, owner, sessionID)
}

// PromptMemories 读取本轮可用的记忆，同时返回同一数据视图里的会话记忆版本。
// 保存快照前用该版本核对期间是否发生删除或修改，避免已删除的记忆重新写回。
func PromptMemories(ctx context.Context, database *gorm.DB, owner string, question model.Message, retry bool) ([]model.SessionMemory, uint64, error) {
	// LEFT JOIN 保留没有有效记忆的会话。重试筛选放在 ON 中，避免过滤掉版本行。
	join := "LEFT JOIN session_memories AS m ON m.session_id = sessions.id AND m.user_name = sessions.user_name AND m.status = ?"
	args := []any{memoryActive}
	if retry {
		join += " AND m.applied_through < ? AND m.source_message_id < ? AND m.updated_at < ?"
		args = append(args, question.ID, question.ID, question.CreatedAt)
	}
	var found []struct {
		model.SessionMemory
		MemoryRevision uint64
	}
	err := metrics.GroupQueries(database.WithContext(ctx), metrics.DBMemory).Model(&model.Session{}).
		Select("sessions.memory_revision, m.*").Joins(join, args...).
		Where("sessions.id = ? AND sessions.user_name = ?", question.SessionID, owner).
		Order("m.id DESC").Limit(maxActiveMemories).Find(&found).Error
	if err != nil {
		return nil, 0, err
	}
	if len(found) == 0 {
		return nil, 0, gorm.ErrRecordNotFound
	}
	rows := make([]model.SessionMemory, 0, len(found))
	for _, row := range found {
		if row.ID != 0 {
			rows = append(rows, row.SessionMemory)
		}
	}
	return rows, found[0].MemoryRevision, nil
}

// MemoryGroupStates 在同一个一致性快照里读取版本和事项，避免旧状态配上新版本。
func MemoryGroupStates(ctx context.Context, database *gorm.DB, owner, sessionID string, groupIDs []string) (map[string]string, uint64, error) {
	var session model.Session
	var states map[string]string
	err := metrics.GroupQueries(database.WithContext(ctx), metrics.DBMemory).Transaction(func(tx *gorm.DB) error {
		if err := tx.Select("memory_revision").Where("id = ? AND user_name = ?", sessionID, owner).Take(&session).Error; err != nil {
			return err
		}
		var err error
		states, err = memoryGroupStates(tx, owner, sessionID, groupIDs)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return states, session.MemoryRevision, err
}

// memoryGroupStates 在给定连接或事务里核对逻辑事项状态。
func memoryGroupStates(db *gorm.DB, owner, sessionID string, groupIDs []string) (map[string]string, error) {
	if len(groupIDs) == 0 {
		return nil, nil
	}
	var rows []model.SessionMemory
	err := memoryRows(db, owner, sessionID).
		Select("memory_group_id", "status").Where("memory_group_id IN ?", groupIDs).
		Where("status IN ?", []string{memoryActive, memoryDeleted}).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	states := make(map[string]string, len(rows))
	for _, row := range rows {
		if row.Status == memoryDeleted {
			states[row.MemoryGroupID] = memoryDeleted
			continue
		}
		if states[row.MemoryGroupID] == "" {
			states[row.MemoryGroupID] = memoryActive
		}
	}
	return states, nil
}

// MemoryGroupIDs 把旧格式快照里的记忆编号换算成逻辑编号。
func MemoryGroupIDs(ctx context.Context, database *gorm.DB, owner, sessionID string, ids []uint) (map[uint]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []model.SessionMemory
	err := memoryRows(metrics.GroupQueries(database.WithContext(ctx), metrics.DBMemory), owner, sessionID).
		Select("id", "memory_group_id").Where("id IN ?", ids).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	groups := make(map[uint]string, len(rows))
	for _, row := range rows {
		if row.MemoryGroupID != "" {
			groups[row.ID] = row.MemoryGroupID
		}
	}
	return groups, nil
}

func activeMemories(db *gorm.DB, owner, sessionID string) ([]model.SessionMemory, error) {
	rows := []model.SessionMemory{}
	err := memoryRows(db, owner, sessionID).Where("status = ?", memoryActive).
		Order("id DESC").Limit(maxActiveMemories).Find(&rows).Error
	return rows, err
}

// Save 新增或修改一条事项，并在同一事务里让旧摘要失效。
func (s *MemoryStore) Save(ctx context.Context, owner, sessionID string, id uint, desired memory.Input) (model.SessionMemory, error) {
	var result model.SessionMemory
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := memorySession(tx, owner, sessionID, true); err != nil {
			return err
		}

		var current model.SessionMemory
		if id > 0 {
			if err := memoryRows(tx, owner, sessionID).Where("id = ? AND status = ?", id, memoryActive).Take(&current).Error; err != nil {
				return err
			}
			desired.Key = current.MemoryKey
			if desired.Kind == "" {
				desired.Kind = current.Kind
			}
			if desired.Content == "" {
				desired.Content = current.Content
			}
			if desired.Content == current.Content && desired.SourceMessageID == 0 {
				desired.SourceMessageID = current.SourceMessageID
			}
		} else {
			desired.Key = memory.Key(desired.Key)
			err := memoryRows(tx, owner, sessionID).Where("memory_key = ? AND status = ?", desired.Key, memoryActive).
				Take(&current).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if current.ID != 0 {
				return memory.ErrInvalidMemory
			}
			var count int64
			if err := memoryRows(tx, owner, sessionID).Where("status = ?", memoryActive).Count(&count).Error; err != nil {
				return err
			}
			if count >= maxActiveMemories {
				return memory.ErrMemoryLimit
			}
		}

		input, err := memory.Normalize(desired)
		if err != nil {
			return err
		}
		var documentIDs []uint
		if input.SourceMessageID != 0 {
			var source model.Message
			if err := tx.Where("id = ? AND session_id = ? AND user_name = ? AND is_user = ?", input.SourceMessageID, sessionID, owner, true).Take(&source).Error; err != nil {
				return err
			}
			if !strings.Contains(source.Content, input.Content) || memory.Sensitive(source.Content) {
				return memory.ErrInvalidMemory
			}
			documentIDs, err = sourceMemoryDocuments(tx, owner, sessionID, source.ID)
			if err != nil {
				return err
			}
		}
		var latest uint
		if err := tx.Model(&model.Message{}).Where("session_id = ? AND user_name = ?", sessionID, owner).
			Select("COALESCE(MAX(id), 0)").Scan(&latest).Error; err != nil {
			return err
		}
		result = model.SessionMemory{
			UserName: owner, SessionID: sessionID, MemoryKey: input.Key, Kind: input.Kind, Content: input.Content,
			SourceMessageID: input.SourceMessageID, AppliedThrough: latest, DocumentIDs: documentIDs, Status: memoryActive,
		}
		if current.ID != 0 {
			result.ID, result.CreatedAt = current.ID, current.CreatedAt
			// 修改沿用原逻辑编号；升级前的记录还没有编号时补一个。
			result.MemoryGroupID = current.MemoryGroupID
			if result.MemoryGroupID == "" {
				result.MemoryGroupID = memory.NewGroupID()
			}
			if err := tx.Save(&result).Error; err != nil {
				return err
			}
		} else {
			// 每次新增都建立新的逻辑编号，删除后重建同名事项不会复用旧编号。
			result.MemoryGroupID = memory.NewGroupID()
			if err := tx.Create(&result).Error; err != nil {
				return err
			}
		}
		return invalidateMemorySummary(tx, owner, sessionID, current.ID > 0)
	})
	return result, err
}

// Delete 软删除一条事项。同一逻辑编号下的记录一起标记删除并清空正文，
// 删除之后再新建的同名事项使用新的逻辑编号，旧问答快照不会恢复已删除的内容。
func (s *MemoryStore) Delete(ctx context.Context, owner, sessionID string, id uint) error {
	var groupID string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := memorySession(tx, owner, sessionID, true); err != nil {
			return err
		}
		var row model.SessionMemory
		if err := memoryRows(tx, owner, sessionID).Where("id = ? AND status = ?", id, memoryActive).Take(&row).Error; err != nil {
			return err
		}
		groupID = row.MemoryGroupID
		rows := []model.SessionMemory{row}
		if row.MemoryGroupID != "" {
			if err := memoryRows(tx, owner, sessionID).Where("memory_group_id = ?", row.MemoryGroupID).Find(&rows).Error; err != nil {
				return err
			}
		} else {
			// 升级前的记录可能还没有逻辑编号：删除时补一个，历史快照清理才有归属。
			groupID = memory.NewGroupID()
			if err := tx.Model(&model.SessionMemory{}).Where("id = ?", row.ID).
				UpdateColumn("memory_group_id", groupID).Error; err != nil {
				return err
			}
		}
		for i := range rows {
			if rows[i].Status == memoryDeleted {
				continue
			}
			change := tx.Model(&model.SessionMemory{}).Where("id = ?", rows[i].ID).UpdateColumns(map[string]any{
				"status": memoryDeleted, "content": "", "deleted_digest": memoryDigest(rows[i].Content), "document_ids": nil,
			})
			if change.Error != nil {
				return change.Error
			}
			if change.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
		}
		if err := invalidateMemorySummary(tx, owner, sessionID, true); err != nil {
			return err
		}
		// 删除与清理任务同时提交：删除成功的事项一定会有后续快照清理。
		return enqueueSnapshotCleanup(tx, owner, sessionID, groupID)
	})
	// 删除标记立即生效，历史快照由后台任务分批清理。
	return err
}

func invalidateMemorySummary(tx *gorm.DB, owner, sessionID string, clear bool) error {
	// 记忆变化会让已有摘要不再完整，同时提升记忆版本和摘要版本。
	if err := tx.Model(&model.Session{}).Where("id = ? AND user_name = ?", sessionID, owner).
		UpdateColumns(map[string]any{
			"memory_revision":  gorm.Expr("memory_revision + 1"),
			"summary_revision": gorm.Expr("summary_revision + 1"),
		}).Error; err != nil {
		return err
	}
	if clear {
		return tx.Model(&model.SessionSummary{}).Where("session_id = ? AND user_name = ?", sessionID, owner).
			UpdateColumns(map[string]any{"content": "", "document_ids": nil}).Error
	}
	return nil
}

func sourceMemoryDocuments(tx *gorm.DB, owner, sessionID string, messageID uint) ([]uint, error) {
	var turn model.ChatTurn
	err := tx.Select("context_document_ids, status").Where("session_id = ? AND user_name = ? AND user_message_id = ?", sessionID, owner, messageID).Take(&turn).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err == nil && turn.Status != model.ChatCompleted {
		return nil, memory.ErrInvalidMemory
	}
	return turn.ContextDocumentIDs, err
}

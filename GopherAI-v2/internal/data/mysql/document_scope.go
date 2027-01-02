package mysql

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/domain/document"
	"GopherAI/model"
	"context"
	"database/sql"
	"errors"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const allDocuments = "all"

var ErrInvalidDocumentScope = errors.New("请选择当前账号中仍可使用的资料。")

type ScopeConflict struct{ Version uint64 }

func (*ScopeConflict) Error() string {
	return "资料范围已变化，请核对后重试。"
}

type DocumentScopeRequest = document.DocumentScopeRequest

type ScopeDocument struct {
	ID        uint   `json:"id,string"`
	FileName  string `json:"fileName"`
	Available bool   `json:"available"`
}

type DocumentScope struct {
	Version   uint64          `json:"scopeVersion,string"`
	Mode      string          `json:"mode"`
	Documents []ScopeDocument `json:"documents"`
}

type TurnDocuments = document.TurnDocuments

func (s *ChatStore) GetDocumentScope(ctx context.Context, username, sessionID string) (DocumentScope, error) {
	var scope DocumentScope
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var conversation model.Session
		if err := tx.Where("id = ? AND user_name = ?", sessionID, username).Take(&conversation).Error; err != nil {
			return err
		}
		owner, err := AccountID(tx, username, false)
		if err != nil {
			return err
		}
		scope, err = readDocumentScope(tx, conversation, owner)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return scope, err
}

func (s *ChatStore) SaveDocumentScope(ctx context.Context, username, sessionID string, req DocumentScopeRequest) (DocumentScope, error) {
	var scope DocumentScope
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var conversation model.Session
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND user_name = ?", sessionID, username).Take(&conversation).Error; err != nil {
			return err
		}
		owner, err := AccountID(tx, username, true)
		if err != nil {
			return err
		}
		if _, err := saveDocumentScope(tx, &conversation, owner, req, false); err != nil {
			return err
		}
		scope, err = readDocumentScope(tx, conversation, owner)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return scope, err
}

func saveDocumentScope(tx *gorm.DB, conversation *model.Session, owner int64, req DocumentScopeRequest, newSession bool) ([]uint, error) {
	tx = metrics.GroupQueries(tx, metrics.DBDocument)
	if req.ExpectedScopeVersion != nil && *req.ExpectedScopeVersion != conversation.DocumentScopeVersion {
		return nil, &ScopeConflict{conversation.DocumentScopeVersion}
	}
	mode := req.Mode
	if (mode != document.SelectedMode && mode != allDocuments) || len(req.DocumentIDs) > document.MaxDocuments ||
		(mode == allDocuments && len(req.DocumentIDs) != 0) {
		return nil, ErrInvalidDocumentScope
	}
	// 记录变化前的选择，用于判断资料范围是否真的改变。
	previousMode, previousIDs := conversation.DocumentMode, []uint{}
	if previousMode == document.SelectedMode {
		if err := tx.Model(&model.SessionDocument{}).Where("session_id = ?", conversation.ID).
			Order("document_id ASC").Pluck("document_id", &previousIDs).Error; err != nil {
			return nil, err
		}
	}
	ids := make([]uint, 0, len(req.DocumentIDs))
	for _, value := range req.DocumentIDs {
		id, ok := document.ParseID(value)
		if !ok {
			return nil, ErrInvalidDocumentScope
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		mode = allDocuments
	} else {
		var count int64
		query := tx.Model(&model.Document{}).Where("user_id = ? AND id IN ?", owner, ids)

		if err := query.Count(&count).Error; err != nil {
			return nil, err
		}
		if count != int64(len(ids)) {
			return nil, ErrInvalidDocumentScope
		}
	}
	// 资料范围变化会让已有摘要依赖的资料失效，提升摘要版本让在途后台任务放弃旧结果。
	if previousMode == mode && slices.Equal(previousIDs, ids) {
		return ids, nil
	}
	if err := tx.Model(conversation).UpdateColumns(map[string]any{
		"document_scope_version": gorm.Expr("document_scope_version + 1"), "document_mode": mode, "summary_revision": gorm.Expr("summary_revision + 1"),
	}).Error; err != nil {
		return nil, err
	}
	conversation.DocumentMode = mode
	conversation.DocumentScopeVersion++
	if !newSession {
		if err := tx.Where("session_id = ?", conversation.ID).Delete(&model.SessionDocument{}).Error; err != nil {
			return nil, err
		}
	}
	if len(ids) == 0 {
		return ids, nil
	}
	links := make([]model.SessionDocument, 0, len(ids))
	for _, id := range ids {
		links = append(links, model.SessionDocument{SessionID: conversation.ID, DocumentID: id})
	}
	return ids, tx.Create(&links).Error
}

func readDocumentScope(tx *gorm.DB, conversation model.Session, owner int64) (DocumentScope, error) {
	scope := DocumentScope{Version: conversation.DocumentScopeVersion, Mode: allDocuments, Documents: []ScopeDocument{}}
	if conversation.DocumentMode != document.SelectedMode {
		return scope, nil
	}
	scope.Mode = document.SelectedMode
	err := tx.Unscoped().Model(&model.Document{}).
		Select("documents.id, documents.file_name, documents.deleted_at IS NULL AS available").
		Joins("JOIN session_documents ON session_documents.document_id = documents.id").
		Where("session_documents.session_id = ? AND documents.user_id = ?", conversation.ID, owner).
		Order("documents.id ASC").Scan(&scope.Documents).Error
	return scope, err
}

func activeDocumentIDs(tx *gorm.DB, owner int64, conversation model.Session, retry *model.ChatTurn) ([]uint, error) {
	ids := []uint{}
	query := metrics.GroupQueries(tx, metrics.DBDocument).Model(&model.Document{}).Where("documents.user_id = ?", owner)
	switch {
	case retry != nil:
		if len(retry.DocumentIDs) == 0 {
			return ids, nil
		}
		query = query.Where("documents.id IN ?", retry.DocumentIDs)
	case conversation.DocumentMode == document.SelectedMode:
		query = query.Joins("JOIN session_documents ON session_documents.document_id = documents.id").
			Where("session_documents.session_id = ?", conversation.ID)
	}
	err := query.Order("documents.id ASC").Pluck("documents.id", &ids).Error
	return ids, err
}

// The choice version covers edits. Deleting a file can also shrink a saved selection.
func matchesScope(mode string, active []uint, expected []string) bool {
	if mode != document.SelectedMode {
		return expected == nil
	}
	if expected == nil || len(expected) != len(active) {
		return false
	}
	ids := make([]uint, len(expected))
	for i, raw := range expected {
		id, ok := document.ParseID(raw)
		if !ok {
			return false
		}
		ids[i] = id
	}
	slices.Sort(ids)
	return slices.Equal(ids, active)
}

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

const (
	allDocuments      = "all"
	SelectedDocuments = "selected"
)

var ErrInvalidDocumentScope = errors.New("请选择当前账号中仍可使用的资料。")

type DocumentScopeRequest struct {
	Mode        string   `json:"mode"`
	DocumentIDs []string `json:"documentIds"`
}

type ScopeDocument struct {
	ID        uint   `json:"id,string"`
	FileName  string `json:"fileName"`
	Available bool   `json:"available"`
}

type DocumentScope struct {
	Mode      string          `json:"mode"`
	Documents []ScopeDocument `json:"documents"`
}

type TurnDocuments struct {
	Owner int64
	Mode  string
	IDs   []uint
}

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
		if err := saveDocumentScope(tx, &conversation, owner, req, false); err != nil {
			return err
		}
		scope, err = readDocumentScope(tx, conversation, owner)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return scope, err
}

func saveDocumentScope(tx *gorm.DB, conversation *model.Session, owner int64, req DocumentScopeRequest, newSession bool) error {
	tx = metrics.GroupQueries(tx, metrics.DBDocument)
	mode := req.Mode
	if (mode != SelectedDocuments && mode != allDocuments) || len(req.DocumentIDs) > document.MaxDocuments ||
		(mode == allDocuments && len(req.DocumentIDs) != 0) {
		return ErrInvalidDocumentScope
	}
	// 记录变化前的选择，用于判断资料范围是否真的改变。
	previousMode, previousIDs := conversation.DocumentMode, []uint{}
	if previousMode == SelectedDocuments {
		if err := tx.Model(&model.SessionDocument{}).Where("session_id = ?", conversation.ID).
			Order("document_id ASC").Pluck("document_id", &previousIDs).Error; err != nil {
			return err
		}
	}
	ids := make([]uint, 0, len(req.DocumentIDs))
	for _, value := range req.DocumentIDs {
		id, ok := document.ParseID(value)
		if !ok {
			return ErrInvalidDocumentScope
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
		if newSession {
			query = query.Unscoped()
		}
		if err := query.Count(&count).Error; err != nil {
			return err
		}
		if count != int64(len(ids)) {
			return ErrInvalidDocumentScope
		}
	}
	// 资料范围变化会让已有摘要依赖的资料失效，提升摘要版本让在途后台任务放弃旧结果。
	if previousMode == mode && slices.Equal(previousIDs, ids) {
		return nil
	}
	if err := tx.Model(conversation).UpdateColumns(map[string]any{
		"document_mode": mode, "summary_revision": gorm.Expr("summary_revision + 1"),
	}).Error; err != nil {
		return err
	}
	conversation.DocumentMode = mode
	if !newSession {
		if err := tx.Where("session_id = ?", conversation.ID).Delete(&model.SessionDocument{}).Error; err != nil {
			return err
		}
	}
	if len(ids) == 0 {
		return nil
	}
	links := make([]model.SessionDocument, 0, len(ids))
	for _, id := range ids {
		links = append(links, model.SessionDocument{SessionID: conversation.ID, DocumentID: id})
	}
	return tx.Create(&links).Error
}

func readDocumentScope(tx *gorm.DB, conversation model.Session, owner int64) (DocumentScope, error) {
	scope := DocumentScope{Mode: allDocuments, Documents: []ScopeDocument{}}
	if conversation.DocumentMode != SelectedDocuments {
		return scope, nil
	}
	scope.Mode = SelectedDocuments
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
	case conversation.DocumentMode == SelectedDocuments:
		query = query.Joins("JOIN session_documents ON session_documents.document_id = documents.id").
			Where("session_documents.session_id = ?", conversation.ID)
	}
	err := query.Order("documents.id ASC").Pluck("documents.id", &ids).Error
	return ids, err
}

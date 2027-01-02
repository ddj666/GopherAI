package mysql

import (
	"context"

	"time"

	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type VectorStore struct {
	db   *gorm.DB
	spec retrieval.Spec
}

func NewVectorStore(db *gorm.DB, spec retrieval.Spec) *VectorStore { return &VectorStore{db, spec} }

func NewIndexedDocuments(db *gorm.DB, spec retrieval.Spec) *Documents {
	return &Documents{db: db, spec: spec}
}

func indexRow(tx *gorm.DB, owner int64, id uint, version string) *gorm.DB {
	return tx.Model(&model.DocumentVectorIndex{}).Where("user_id = ? AND document_id = ? AND index_version = ?", owner, id, version)
}

func enqueue(tx *gorm.DB, x model.DocumentVectorIndex, action string) error {
	j := model.DocumentVectorJob{UserID: x.UserID, DocumentID: x.DocumentID, IndexVersion: x.IndexVersion, Generation: x.Generation, Action: action, Status: "pending", NextRetryAt: time.Now()}
	return tx.Create(&j).Error
}

func createIndex(tx *gorm.DB, s retrieval.Spec, d model.Document, n int) error {
	if n == 0 {
		return retrieval.ErrStale
	}
	x := model.DocumentVectorIndex{UserID: d.UserID, DocumentID: d.ID, IndexVersion: s.Version, Generation: 1, EmbeddingModel: s.Model, Dimension: s.Dimension, Status: "pending", ContentHash: retrieval.Hash(d.Content), TotalSections: n}
	if err := tx.Create(&x).Error; err != nil {
		return err
	}
	return enqueue(tx, x, "upsert")
}

// Stop the old writer before scheduling removal. Deletion never requires the text.
func retire(tx *gorm.DB, x model.DocumentVectorIndex) error {
	if err := tx.Model(&model.DocumentVectorJob{}).Where("document_id=? AND index_version=? AND generation=? AND action='upsert'", x.DocumentID, x.IndexVersion, x.Generation).
		Updates(map[string]any{"status": "success", "lease_until": nil, "lease_token": "", "last_error": ""}).Error; err != nil {
		return err
	}
	return enqueue(tx, x, "delete")
}

func removeIndexes(tx *gorm.DB, user int64, id uint) error {
	var rows []model.DocumentVectorIndex
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id=? AND document_id=? AND status NOT IN ?", user, id, []string{"deleting", "deleted"}).Find(&rows).Error; err != nil {
		return err
	}
	for _, x := range rows {
		if err := retire(tx, x); err != nil {
			return err
		}
		if err := tx.Model(&x).Updates(map[string]any{"status": "deleting", "last_error": ""}).Error; err != nil {
			return err
		}
	}
	return nil
}

// Schedule locks the document first, just like deletion. A repair must match the observed generation.
func (s *VectorStore) Schedule(ctx context.Context, user int64, id uint, repair int64) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var doc model.Document
		lock := clause.Locking{Strength: "UPDATE"}
		if err := tx.Clauses(lock).Where("user_id=? AND id=?", user, id).Take(&doc).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.DocumentSection{}).Where("document_id=?", id).Count(&count).Error; err != nil {
			return err
		}
		var x model.DocumentVectorIndex
		err := indexRow(tx, user, id, s.spec.Version).Clauses(lock).Limit(1).Find(&x).Error
		if err == nil && x.ID == 0 && repair == 0 {
			return createIndex(tx, s.spec, doc, int(count))
		}
		if err != nil {
			return err
		}
		if repair == 0 {
			return nil
		}
		if count == 0 || x.Generation != repair || x.Status != "ready" {
			return retrieval.ErrStale
		}
		if err := retire(tx, x); err != nil {
			return err
		}
		x.Generation++
		x.IndexedSections = 0
		x.TotalSections = int(count)
		x.ContentHash = retrieval.Hash(doc.Content)
		x.Status = "pending"
		x.LastError = ""
		x.EmbeddingModel = s.spec.Model
		x.Dimension = s.spec.Dimension
		if err := tx.Save(&x).Error; err != nil {
			return err
		}
		return enqueue(tx, x, "upsert")
	})
}

func (s *VectorStore) Batch(ctx context.Context, id uint, after, limit int) ([]model.DocumentSection, error) {
	var rows []model.DocumentSection
	err := s.db.WithContext(ctx).Where("document_id=? AND position>?", id, after).Order("position").Limit(limit).Find(&rows).Error
	return rows, err
}

func (s *VectorStore) Document(ctx context.Context, user int64, id uint) (model.Document, error) {
	return NewDocuments(s.db).Read(ctx, user, id)
}

func (s *VectorStore) Index(ctx context.Context, user int64, id uint) (model.DocumentVectorIndex, error) {
	var x model.DocumentVectorIndex
	err := indexRow(s.db.WithContext(ctx), user, id, s.spec.Version).Limit(1).Find(&x).Error
	return x, err
}

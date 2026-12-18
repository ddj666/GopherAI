package mysql

import (
	"context"
	"errors"
	"time"

	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const availableJob = "((status='pending' AND next_retry_at<=?) OR (status='running' AND lease_until<=?))"

func (s *VectorStore) Claim(ctx context.Context, lease time.Duration) (model.DocumentVectorJob, error) {
	return s.claim(ctx, lease, false)
}

func (s *VectorStore) ClaimDelete(ctx context.Context, lease time.Duration) (model.DocumentVectorJob, error) {
	return s.claim(ctx, lease, true)
}
func (s *VectorStore) claim(ctx context.Context, lease time.Duration, onlyDelete bool) (model.DocumentVectorJob, error) {
	var j model.DocumentVectorJob
	db := s.db.WithContext(ctx)
	now := time.Now()
	// Pick without holding a job lock. All transactions then lock index before job.
	jobs := db
	if onlyDelete {
		jobs = db.Where("action=?", "delete")
	}
	if err := jobs.Where("index_version=?", s.spec.Version).Where(availableJob, now, now).Order("next_retry_at,id").Limit(1).Find(&j).Error; err != nil || j.ID == 0 {
		return j, err
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		var x model.DocumentVectorIndex
		if err := indexRow(tx, j.UserID, j.DocumentID, j.IndexVersion).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&x).Error; err != nil {
			return err
		}
		now = time.Now()
		token := uuid.NewString()
		until := now.Add(lease)
		result := tx.Model(&model.DocumentVectorJob{}).Where("id=?", j.ID).Where(availableJob, now, now).Updates(map[string]any{"status": "running", "lease_token": token, "lease_until": until, "attempts": gorm.Expr("attempts+1")})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return retrieval.ErrStale
		}
		if j.Action == "upsert" {
			if x.Generation != j.Generation || (x.Status != "pending" && x.Status != "processing") {
				return retrieval.ErrStale
			}
			if err := tx.Model(&x).Update("status", "processing").Error; err != nil {
				return err
			}
		}
		return tx.First(&j, j.ID).Error
	})
	if errors.Is(err, retrieval.ErrStale) {
		return model.DocumentVectorJob{}, nil
	}
	return j, err
}

func leased(tx *gorm.DB, j model.DocumentVectorJob) *gorm.DB {
	return tx.Model(&model.DocumentVectorJob{}).Where("id=? AND status='running' AND lease_token=? AND lease_until>?", j.ID, j.LeaseToken, time.Now())
}

func changed(r *gorm.DB) error {
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return retrieval.ErrStale
	}
	return nil
}

func (s *VectorStore) Renew(ctx context.Context, j model.DocumentVectorJob, lease time.Duration) error {
	return changed(leased(s.db.WithContext(ctx), j).Update("lease_until", time.Now().Add(lease)))
}

// A stale execution cannot publish progress or finish a reclaimed job.
func (s *VectorStore) Progress(ctx context.Context, j model.DocumentVectorJob, n int) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var x model.DocumentVectorIndex
		if err := indexRow(tx, j.UserID, j.DocumentID, j.IndexVersion).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&x).Error; err != nil {
			return err
		}
		if x.Generation != j.Generation || x.Status != "processing" {
			return retrieval.ErrStale
		}
		var count int64
		if err := leased(tx, j).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return retrieval.ErrStale
		}
		if n > x.IndexedSections {
			return tx.Model(&x).Update("indexed_sections", n).Error
		}
		return nil
	})
}

func (s *VectorStore) Finish(ctx context.Context, j model.DocumentVectorJob, reason string, delay time.Duration) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var x model.DocumentVectorIndex
		if err := indexRow(tx, j.UserID, j.DocumentID, j.IndexVersion).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&x).Error; err != nil {
			return err
		}
		status, state := "success", "ready"
		if j.Action == "delete" {
			state = "deleted"
		}
		updates := map[string]any{"lease_until": nil, "lease_token": "", "last_error": reason}
		if reason != "" {
			status, state = "failed", "failed"
			if delay > 0 {
				status, state = "pending", "pending"
				updates["next_retry_at"] = time.Now().Add(delay)
			}
			if j.Action == "delete" {
				state = "deleting"
			}
		}
		updates["status"] = status
		if err := changed(leased(tx, j).Updates(updates)); err != nil {
			return err
		}
		if j.Action == "delete" {
			if x.Generation != j.Generation || x.Status != "deleting" {
				return nil
			}
		} else if x.Generation != j.Generation || x.Status != "processing" {
			return retrieval.ErrStale
		}
		values := map[string]any{"status": state, "last_error": reason}
		if state == "deleted" {
			values["indexed_sections"] = 0
		}
		return tx.Model(&x).Updates(values).Error
	})
}

func (s *VectorStore) Statuses(ctx context.Context, owner int64, ids []uint) ([]model.DocumentVectorIndex, error) {
	var rows []model.DocumentVectorIndex
	err := s.db.WithContext(ctx).Select("document_id,status,indexed_sections,total_sections").
		Where("user_id=? AND document_id IN ? AND index_version=? AND embedding_model=? AND dimension=?", owner, ids, s.spec.Version, s.spec.Model, s.spec.Dimension).
		Where("status IN ?", []string{"pending", "processing", "failed", "ready"}).Find(&rows).Error
	return rows, err
}

// Lock in deletion order. Only a failed upsert of this exact generation
// may be rearmed. A concurrent click cannot reset the retry budget again.
func (s *VectorStore) Reindex(ctx context.Context, user int64, id uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		lock := clause.Locking{Strength: "UPDATE"}
		var doc model.Document
		if err := tx.Clauses(lock).Select("id").Where("user_id=? AND id=?", user, id).Take(&doc).Error; err != nil {
			return err
		}
		var x model.DocumentVectorIndex
		err := indexRow(tx, user, id, s.spec.Version).Clauses(lock).Where("status='failed' AND embedding_model=? AND dimension=?", s.spec.Model, s.spec.Dimension).Take(&x).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return retrieval.ErrStale
		}
		if err != nil {
			return err
		}
		if err = changed(tx.Model(&x).Updates(map[string]any{"status": "pending", "last_error": ""})); err != nil {
			return err
		}
		return changed(tx.Model(&model.DocumentVectorJob{}).Where("user_id=? AND document_id=? AND index_version=? AND generation=? AND action='upsert' AND status='failed'", user, id, s.spec.Version, x.Generation).Updates(resetJob()))
	})
}
func resetJob() map[string]any {
	return map[string]any{"status": "pending", "attempts": 0, "last_error": "", "next_retry_at": time.Now()}
}

// Re-arm completed deletes if a previous lease wrote after deletion.
// Never delete a live generation, including a writer reclaimed by another worker.
func (s *VectorStore) Compensate(ctx context.Context, r retrieval.StoredRevision) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var x model.DocumentVectorIndex
		if err := indexRow(tx, r.UserID, r.DocumentID, s.spec.Version).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&x).Error; err != nil {
			return err
		}
		if x.Generation < r.Generation || x.Generation == r.Generation && x.Status != "deleted" && x.Status != "deleting" {
			return nil
		}
		if x.Generation == r.Generation && x.Status == "deleted" {
			if err := tx.Model(&x).Update("status", "deleting").Error; err != nil {
				return err
			}
		}
		return tx.Model(&model.DocumentVectorJob{}).Where("user_id=? AND document_id=? AND index_version=? AND generation=? AND action='delete' AND status='success'", r.UserID, r.DocumentID, s.spec.Version, r.Generation).Updates(resetJob()).Error
	})
}

func (s *VectorStore) Retry(ctx context.Context, user int64, id uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := indexRow(tx, user, id, s.spec.Version).Where("status='failed'").Updates(map[string]any{"status": "pending", "last_error": ""}).Error; err != nil {
			return err
		}
		return tx.Model(&model.DocumentVectorJob{}).Where("user_id=? AND document_id=? AND index_version=? AND status='failed'", user, id, s.spec.Version).Updates(resetJob()).Error
	})
}

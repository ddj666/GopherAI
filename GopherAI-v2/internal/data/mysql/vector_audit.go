package mysql

import (
	"GopherAI/model"
	"context"
)

// Inventory pages through metadata without loading document text or creating tables.
func (s *VectorStore) Inventory(ctx context.Context, user int64, after uint) ([]model.Document, error) {
	var rows []model.Document
	q := s.db.WithContext(ctx).Unscoped().Model(&model.Document{}).Select("id,user_id,deleted_at").Where("id>?", after)
	if user != 0 {
		q = q.Where("user_id=?", user)
	}
	err := q.Order("id").Limit(100).Find(&rows).Error
	return rows, err
}

func (s *VectorStore) SectionCount(ctx context.Context, id uint) (int64, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&model.DocumentSection{}).Where("document_id=?", id).Count(&n).Error
	return n, err
}

package mysql

import (
	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
	"context"
)

func (s *VectorStore) Ready(ctx context.Context, owner int64, ids []uint) ([]retrieval.Revision, error) {
	var rows []retrieval.Revision
	err := s.db.WithContext(ctx).Model(&model.DocumentVectorIndex{}).
		Select("document_id, generation").
		Where("user_id=? AND document_id IN ? AND index_version=? AND embedding_model=? AND dimension=? AND status='ready'", owner, ids, s.spec.Version, s.spec.Model, s.spec.Dimension).
		Scan(&rows).Error
	return rows, err
}

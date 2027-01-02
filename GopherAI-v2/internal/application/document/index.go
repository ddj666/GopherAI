package document

import (
	"context"
	"errors"

	"GopherAI/internal/domain/retrieval"
	"GopherAI/model"
)

type IndexStatus struct {
	Status   string `json:"status"`
	Indexed  int    `json:"indexedSections"`
	Total    int    `json:"totalSections"`
	CanRetry bool   `json:"canRetry"`
}
type IndexRepository interface {
	Statuses(context.Context, int64, []uint) ([]model.DocumentVectorIndex, error)
	Reindex(context.Context, int64, uint) error
}

var ErrNotRetryable = errors.New("当前资料无法重新建立索引，请刷新资料列表。")

// Index reads may be enabled independently of the background worker.
func (s *Service) SetIndex(store IndexRepository, enabled bool) {
	s.index = store
	s.indexEnabled = enabled
}
func (s *Service) enrich(ctx context.Context, owner int64, docs []DocumentInfo) error {
	if s.index == nil || len(docs) == 0 {
		return nil
	}
	ids := make([]uint, len(docs))
	for i, d := range docs {
		ids[i] = d.ID
	}
	rows, err := s.index.Statuses(ctx, owner, ids)
	if err != nil {
		return err
	}
	byID := make(map[uint]IndexStatus, len(rows))
	for _, row := range rows {
		status := row.Status
		if !s.indexEnabled && (status == "processing" || status == "pending") {
			status = "paused"
		}
		byID[row.DocumentID] = IndexStatus{Status: status, Indexed: row.IndexedSections, Total: row.TotalSections, CanRetry: s.indexEnabled && status == "failed"}
	}
	for i := range docs {
		if state, ok := byID[docs[i].ID]; ok {
			docs[i].Index = state
		}
	}
	return nil
}
func (s *Service) Reindex(ctx context.Context, user string, id uint) error {
	owner, err := s.repo.Owner(ctx, user)
	if err != nil {
		return err
	}
	if !s.indexEnabled || s.index == nil {
		return ErrNotRetryable
	}
	err = s.index.Reindex(ctx, owner, id)
	if errors.Is(err, retrieval.ErrStale) {
		return ErrNotRetryable
	}
	return err
}

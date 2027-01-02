package document

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/data/rag"
	"GopherAI/model"
	"context"
	"errors"
	"sync"
)

// TurnReader 只服务于一次问答的工具调用。固定范围内的文件在问答结束前不会被清理。
type TurnReader struct {
	LocalOnly bool // Set before sharing this turn with concurrent tool calls.
	mu        sync.Mutex
	service   *Service
	metadata  map[documentKey]model.Document
	short     map[documentKey]string
}

type documentKey struct {
	owner int64
	id    uint
}

func (s *Service) ForTurn() *TurnReader {
	return &TurnReader{service: s}
}

func (r *TurnReader) PinnedMetadata(ctx context.Context, owner int64, ids []uint) ([]model.Document, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var missing []uint
	for _, id := range ids {
		if _, ok := r.metadata[documentKey{owner, id}]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		docs, err := r.service.repo.Pinned(ctx, owner, missing)
		if err != nil {
			return nil, err
		}
		if r.metadata == nil {
			r.metadata = make(map[documentKey]model.Document, len(ids))
		}
		for _, doc := range docs {
			r.metadata[documentKey{owner, doc.ID}] = doc
		}
	}
	result := make([]model.Document, 0, len(ids))
	for _, id := range ids {
		doc, ok := r.metadata[documentKey{owner, id}]
		if !ok {
			return nil, errors.New("pinned document unavailable")
		}
		result = append(result, doc)
	}
	return result, nil
}

// LoadSections checks each pinned document before accessing the cache. Cold
// documents are read together in one query, even when other documents hit.
func (r *TurnReader) LoadSections(ctx context.Context, owner int64, ids []uint) ([]rag.Snapshot, error) {
	s := r.service
	docs, err := r.PinnedMetadata(ctx, owner, ids)
	if err != nil {
		return nil, err
	}
	snapshots := make([]rag.Snapshot, len(docs))
	loads := make([]*sectionLoad, len(docs))
	cold := make([]uint, 0, len(docs))
	leaders := make(map[sectionKey]int)
	hits := 0
	for i, doc := range docs {
		snapshots[i].Document = doc
		if doc.DeletedAt.Valid {
			// In-flight turns can still read this file from MySQL.
			cold = append(cold, doc.ID)
			continue
		}
		key := sectionKey{owner, doc.ID, doc.UpdatedAt.UnixNano()}
		sections, load, leader := s.sections.reserve(key)
		snapshots[i].Sections, snapshots[i].Prepared, loads[i] = sections.sections, sections.prepared, load
		if leader {
			cold = append(cold, doc.ID)
			leaders[key] = i
		} else if load == nil {
			hits++
		}
	}
	meter := metrics.From(ctx)
	meter.DocumentReads(hits, len(cold), 0)
	if len(cold) > 0 {
		loaded, active, err := s.repo.Sections(ctx, owner, cold)
		for key, i := range leaders {
			s.sections.publish(ctx, key, loads[i], docs[i].FileName, loaded[key.id], active[key.id], err)
		}
		if err != nil {
			return nil, err
		}
		for i, doc := range docs {
			if doc.DeletedAt.Valid {
				snapshots[i].Sections = loaded[doc.ID]
			}
		}
	}
	var retry []uint
	for i, load := range loads {
		if load != nil {
			sections, err := load.wait(ctx)
			if err != nil {
				if ctx.Err() != nil || (!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)) {
					return nil, err
				}
				// A canceled leader must not cancel another request waiting for the same file.
				retry = append(retry, docs[i].ID)
			} else {
				snapshots[i].Sections, snapshots[i].Prepared = sections.sections, sections.prepared
			}
		}
	}
	if len(retry) > 0 {
		meter.DocumentReads(0, len(retry), 0)
		loaded, _, err := s.repo.Sections(ctx, owner, retry)
		if err != nil {
			return nil, err
		}
		for i := range snapshots {
			if sections, ok := loaded[docs[i].ID]; ok {
				snapshots[i].Sections = sections
			}
		}
	}
	return snapshots, nil
}

// LoadShortContent fetches a whole document only after keyword search misses.
func (r *TurnReader) LoadShortContent(ctx context.Context, owner int64, id uint) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := documentKey{owner, id}
	if text, ok := r.short[key]; ok {
		return text, nil
	}
	metrics.From(ctx).DocumentReads(0, 0, 1)
	text, err := r.service.repo.ShortContent(ctx, owner, id, rag.MaxShortDocumentBytes)
	if err == nil {
		if r.short == nil {
			r.short = make(map[documentKey]string)
		}
		r.short[key] = text
	}
	return text, err
}

func NewHybridService(repo Repository, r rag.Retriever) *Service {
	s := NewService(repo)
	s.retriever = &r
	return s
}

func (r *TurnReader) Retrieve(ctx context.Context, owner int64, docs []rag.Snapshot, q string, strategy rag.Strategy) (rag.Recall, error) {
	if r.LocalOnly || r.service.retriever == nil {
		return rag.Retriever{}.Retrieve(ctx, owner, docs, q, strategy)
	}
	return r.service.retriever.Retrieve(ctx, owner, docs, q, strategy)
}

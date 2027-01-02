package history

import (
	"GopherAI/common/metrics"
	"context"
	"errors"
	"slices"
	"sync"
)

// A Reader belongs to one generateTurn call. Neither keys nor pages outlive
// its immutable authorization scope. An offset selects a page, not a snapshot.
type LoadTurn func(context.Context, Scope, TurnRef) (Expanded, []uint, error)

const maxSnapshotBytes = 2 << 20

type snapshot struct {
	page Expanded
	ids  []uint
}
type Reader struct {
	scope   Scope
	load    LoadTurn
	mu      sync.Mutex
	used    int
	entries map[uint]snapshot
	aliases map[TurnRef]uint
	pending map[TurnRef]chan struct{}
	hits    int
}

func NewReader(scope Scope, load LoadTurn) *Reader {
	scope.DocumentIDs = slices.Clone(scope.DocumentIDs)
	return &Reader{scope: scope, load: load, entries: make(map[uint]snapshot), aliases: make(map[TurnRef]uint), pending: make(map[TurnRef]chan struct{})}
}
func (r *Reader) Hits() int { r.mu.Lock(); defer r.mu.Unlock(); return r.hits }
func (r *Reader) Read(ctx context.Context, ref TurnRef) (Expanded, []uint, error) {
	ref.Offset = 0
	for {
		if err := ctx.Err(); err != nil {
			return Expanded{}, nil, err
		}
		r.mu.Lock()
		id := r.aliases[ref]
		if ref.Kind == Exact {
			id = ref.Value
		}
		if s, ok := r.entries[id]; ok && r.scope.AllowsExpandedTurn(id) && r.scope.AllowsDocuments(s.ids) {
			r.hits++
			metrics.From(ctx).Count(metrics.HistoryHits, 1)
			r.mu.Unlock()
			return s.page, slices.Clone(s.ids), nil
		}
		if ready := r.pending[ref]; ready != nil {
			r.mu.Unlock()
			select {
			case <-ctx.Done():
				return Expanded{}, nil, ctx.Err()
			case <-ready:
				continue
			}
		}
		ready := make(chan struct{})
		r.pending[ref] = ready
		r.mu.Unlock()
		page, ids, err := r.load(ctx, r.scope, ref)
		r.mu.Lock()
		delete(r.pending, ref)
		close(ready)
		if err == nil {
			err = ctx.Err()
		}
		if err == nil && (!r.scope.AllowsExpandedTurn(page.ID) || !r.scope.AllowsDocuments(ids) || ref.Kind == Exact && page.ID != ref.Value) {
			err = errors.New("历史原文与当前可读范围不匹配")
		}
		if err == nil {
			size := len(page.Text) + 8*len(ids)
			if _, ok := r.entries[page.ID]; !ok && size <= maxSnapshotBytes-r.used {
				r.entries[page.ID] = snapshot{page, slices.Clone(ids)}
				r.used += size
			}
			if s, ok := r.entries[page.ID]; ok {
				r.aliases[ref] = page.ID
				page, ids = s.page, slices.Clone(s.ids)
			}
		}
		r.mu.Unlock()
		if err != nil {
			return Expanded{}, nil, err
		}
		return page, ids, nil
	}
}

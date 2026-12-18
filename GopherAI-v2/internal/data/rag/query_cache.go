package rag

import (
	"container/list"
	"context"
	"crypto/sha256"
	"errors"
	"math"
	"slices"
	"sync"
	"time"

	"GopherAI/internal/domain/retrieval"
)

const queryTemplate = "query-v1"

type queryKey struct {
	owner                    int64
	model, version, template string
	digest                   [32]byte
}
type cachedVector struct {
	key    queryKey
	until  time.Time
	vector []float32
}
type flight struct {
	done chan struct{}
	err  error
}

// QueryCache owns its vectors. Results and document permissions are never cached.
type QueryCache struct {
	spec    retrieval.Spec
	mu      sync.Mutex
	lru     list.List
	entries map[queryKey]*list.Element
	pending map[queryKey]*flight
}

func NewQueryCache(spec retrieval.Spec) *QueryCache {
	return &QueryCache{spec: spec, entries: make(map[queryKey]*list.Element), pending: make(map[queryKey]*flight)}
}

func (c *QueryCache) embed(ctx context.Context, model Embedder, owner int64, q string) ([]float32, bool, error) {
	if c == nil {
		v, err := model.EmbedQuery(ctx, q)
		return v, false, err
	}
	k := queryKey{owner, c.spec.Model, c.spec.Version, queryTemplate, sha256.Sum256([]byte(q))}
	for {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		c.mu.Lock()
		if e := c.entries[k]; e != nil {
			item := e.Value.(cachedVector)
			if time.Now().Before(item.until) {
				c.lru.MoveToFront(e)
				c.mu.Unlock()
				return slices.Clone(item.vector), true, nil
			}
			c.lru.Remove(e)
			delete(c.entries, k)
		}
		if f := c.pending[k]; f != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, false, ctx.Err()
			case <-f.done:
				// A leader can be canceled independently of the waiting chat.
				if f.err != nil && !errors.Is(f.err, context.Canceled) && !errors.Is(f.err, context.DeadlineExceeded) {
					return nil, false, f.err
				}
				continue
			}
		}
		f := &flight{done: make(chan struct{})}
		c.pending[k] = f
		c.mu.Unlock()
		v, err := model.EmbedQuery(ctx, q)
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			var norm float64
			for _, x := range v {
				norm += float64(x) * float64(x)
			}
			if len(v) != c.spec.Dimension || !(norm > 0 && norm <= math.MaxFloat32) {
				err = errors.New("invalid query vector")
			}
		}
		c.mu.Lock()
		if err == nil {
			c.entries[k] = c.lru.PushFront(cachedVector{k, time.Now().Add(10 * time.Minute), slices.Clone(v)})
			if c.lru.Len() > 512 {
				oldest := c.lru.Back()
				delete(c.entries, oldest.Value.(cachedVector).key)
				c.lru.Remove(oldest)
			}
		}
		f.err = err
		delete(c.pending, k)
		close(f.done)
		c.mu.Unlock()
		if err != nil {
			return nil, false, err
		}
		return v, false, nil
	}
}

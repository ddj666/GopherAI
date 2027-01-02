package document

import (
	"container/list"
	"context"
	"sync"
	"time"

	"GopherAI/internal/data/rag"
	"GopherAI/model"
)

const (
	sectionCacheCapacity = 64 << 20
	sectionCacheTTL      = 10 * time.Minute
)

type sectionKey struct {
	owner   int64
	id      uint
	version int64
}

type sectionData struct {
	sections []model.DocumentSection
	prepared *rag.PreparedDocument
}
type cachedSections struct {
	key sectionKey
	sectionData
	size    int
	expires time.Time
}

type sectionLoad struct {
	done chan struct{}
	sectionData
	err     error
	removed bool
}

type sectionCache struct {
	mu      sync.Mutex
	entries map[sectionKey]*list.Element
	recent  list.List
	loading map[sectionKey]*sectionLoad
	bytes   int
}

func (c *sectionCache) reserve(key sectionKey) (sectionData, *sectionLoad, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry := c.entries[key]; entry != nil {
		cached := entry.Value.(cachedSections)
		if time.Now().Before(cached.expires) {
			c.recent.MoveToFront(entry)
			return cached.sectionData, nil, false
		}
		c.evict(entry)
	}
	if load := c.loading[key]; load != nil {
		return sectionData{}, load, false
	}
	load := &sectionLoad{done: make(chan struct{})}
	c.loading[key] = load
	return sectionData{}, load, true
}

func (c *sectionCache) publish(ctx context.Context, key sectionKey, load *sectionLoad, name string, sections []model.DocumentSection, active bool, err error) {
	data := sectionData{sections: sections}
	size := 256 + 128*cap(sections)
	for _, section := range sections {
		size += len(section.Heading) + len(section.Text)
	}
	// No normalization or per-section loop while holding the shared LRU lock.
	if err == nil && active && size <= sectionCacheCapacity {
		data.prepared = rag.PrepareDocument(ctx, name, sections)
		size += data.prepared.Bytes()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	load.sectionData, load.err = data, err
	delete(c.loading, key)
	if err == nil && active && !load.removed && ctx.Err() == nil {
		if size <= sectionCacheCapacity {
			for c.bytes+size > sectionCacheCapacity {
				c.evict(c.recent.Back())
			}
			c.entries[key] = c.recent.PushFront(cachedSections{key, data, size, time.Now().Add(sectionCacheTTL)})
			c.bytes += size
		}
	}
	close(load.done)
}

func (c *sectionCache) evict(entry *list.Element) {
	cached := entry.Value.(cachedSections)
	delete(c.entries, cached.key)
	c.recent.Remove(entry)
	c.bytes -= cached.size
}

func (c *sectionCache) remove(owner int64, id uint) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, entry := range c.entries {
		if key.owner == owner && key.id == id {
			c.evict(entry)
		}
	}
	for key, load := range c.loading {
		if key.owner == owner && key.id == id {
			load.removed = true
		}
	}
}

func (l *sectionLoad) wait(ctx context.Context) (sectionData, error) {
	select {
	case <-ctx.Done():
		return sectionData{}, ctx.Err()
	case <-l.done:
		return l.sectionData, l.err
	}
}

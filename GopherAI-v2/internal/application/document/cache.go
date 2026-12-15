package document

import (
	"container/list"
	"context"
	"sync"
	"time"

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

type cachedSections struct {
	key      sectionKey
	sections []model.DocumentSection
	size     int
	expires  time.Time
}

type sectionLoad struct {
	done     chan struct{}
	sections []model.DocumentSection
	err      error
	removed  bool
}

type sectionCache struct {
	mu      sync.Mutex
	entries map[sectionKey]*list.Element
	recent  list.List
	loading map[sectionKey]*sectionLoad
	bytes   int
}

func (c *sectionCache) reserve(key sectionKey) ([]model.DocumentSection, *sectionLoad, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry := c.entries[key]; entry != nil {
		cached := entry.Value.(cachedSections)
		if time.Now().Before(cached.expires) {
			c.recent.MoveToFront(entry)
			return cached.sections, nil, false
		}
		c.evict(entry)
	}
	if load := c.loading[key]; load != nil {
		return nil, load, false
	}
	load := &sectionLoad{done: make(chan struct{})}
	c.loading[key] = load
	return nil, load, true
}

func (c *sectionCache) publish(key sectionKey, load *sectionLoad, sections []model.DocumentSection, active bool, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	load.sections, load.err = sections, err
	delete(c.loading, key)
	if err == nil && active && !load.removed {
		// The estimate includes text, titles, slice storage and per-entry overhead.
		size := 256 + 128*cap(sections)
		for _, section := range sections {
			size += len(section.Heading) + len(section.Text)
		}
		if size <= sectionCacheCapacity {
			for c.bytes+size > sectionCacheCapacity {
				c.evict(c.recent.Back())
			}
			c.entries[key] = c.recent.PushFront(cachedSections{key, sections, size, time.Now().Add(sectionCacheTTL)})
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

func (l *sectionLoad) wait(ctx context.Context) ([]model.DocumentSection, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-l.done:
		return l.sections, l.err
	}
}

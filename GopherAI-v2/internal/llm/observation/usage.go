// Package observation keeps raw counters local to one HTTP attempt.
package observation

import (
	"GopherAI/common/metrics"
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"sync/atomic"
)

type key struct{}
type wireFrame struct {
	Usage struct {
		Reported counter `json:"total_tokens"`
		Input    counter `json:"prompt_tokens"`
		Output   counter `json:"completion_tokens"`
		Hit      counter `json:"prompt_cache_hit_tokens"`
		Miss     counter `json:"prompt_cache_miss_tokens"`
		Details  struct {
			Cached counter `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
}

type Capture struct {
	frame                   wireFrame
	RetryAfter              atomic.Bool
	LogicalCallNo           int
	Stage                   metrics.ModelStage
	Attempt                 int
	mu                      sync.Mutex
	input, output, reported counter
	hit, miss               counter
	publishCache, additive  bool
	incomplete              bool
}

func Begin(ctx context.Context) (context.Context, *Capture) {
	return BeginAttempt(ctx, metrics.FinalAnswer, 1)
}

func BeginAttempt(ctx context.Context, stage metrics.ModelStage, n int) (context.Context, *Capture) {
	c := &Capture{Stage: stage, Attempt: n}
	return context.WithValue(ctx, key{}, c), c
}
func Current(ctx context.Context) *Capture { c, _ := ctx.Value(key{}).(*Capture); return c }

// Repeated identical usage frames are harmless. Conflicts are sticky.
type counter struct {
	value            int64
	present, invalid bool
}

func (v *counter) add(n *int64) {
	if n == nil {
		return
	}
	if *n < 0 || v.present && *n != v.value {
		v.invalid = true
		return
	}
	v.value = *n
	v.present = true
}
func (v counter) resolve(n int64, known bool) (int64, bool) {
	if v.invalid || v.present && known && n != v.value {
		return 0, false
	}
	if v.present {
		return v.value, true
	}
	return n, known
}

// Observe discards all non-counter fields. A missing value is different from zero.
func (c *Capture) Observe(data []byte)                     { c.ObserveCounters(data, true) }
func (c *Capture) ObserveCounters(data []byte, cache bool) { c.observe(data, cache, false) }

// ObserveAdditive is opt-in for adapters whose total is input plus output.
// Validate only after merging all frames. Never infer a missing component.
func (c *Capture) ObserveAdditive(data []byte, cache bool) { c.observe(data, cache, true) }

func (v *counter) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	n, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil {
		v.invalid = true
		return nil
	}
	v.add(&n)
	return nil
}

func (v *counter) merge(frame counter) {
	if frame.invalid {
		v.invalid = true
	}
	if frame.present {
		v.add(&frame.value)
	}
}
func (c *Capture) observe(data []byte, cache, additive bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Reuse the decoding target only within this attempt. Clear every field
	// before reading a new frame, including missing or null counters.
	c.frame = wireFrame{}
	if json.Unmarshal(data, &c.frame) != nil {
		return
	}
	u := &c.frame.Usage
	if additive {
		c.additive = true
		c.reported.merge(u.Reported)
	}
	c.input.merge(u.Input)
	c.output.merge(u.Output)
	if !cache && !additive {
		return
	}
	c.publishCache = c.publishCache || cache
	// Cache counts may arrive separately from input. Check the merged
	// values against each other only after the last frame of this attempt.
	c.hit.merge(u.Hit)
	c.hit.merge(u.Details.Cached)
	c.miss.merge(u.Miss)
}

// Incomplete marks a gap in this attempt only. Later records cannot
// disprove a conflict hidden in a skipped frame.
func (c *Capture) Incomplete() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.incomplete = true
	c.mu.Unlock()
}

// Merge never fabricates a missing model usage or credits a discount to the budget.
func (c *Capture) Merge(u *metrics.Usage) *metrics.Usage {
	if c == nil || u == nil {
		return u
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.merge(u)
}
func (c *Capture) merge(u *metrics.Usage) *metrics.Usage {
	u.Input, u.InputKnown = c.input.resolve(u.Input, u.HasInput())
	u.Output, u.OutputKnown = c.output.resolve(u.Output, u.HasOutput())
	// Compare by subtraction to avoid overflowing input+output. With an
	// inconsistent sum neither component can be trusted for a budget refund.
	if v := c.reported; v.invalid || v.present && (u.HasInput() && u.Input > v.value || u.HasOutput() && u.Output > v.value || u.HasInput() && u.HasOutput() && v.value-u.Input != u.Output) {
		return &metrics.Usage{}
	}
	hit, known := c.hit.resolve(u.Cached, u.CacheKnown)
	conflict := c.hit.invalid || c.miss.invalid || c.input.invalid || u.CacheInvalid ||
		c.hit.present && u.CacheKnown && !known
	if c.miss.present {
		if !known {
			hit, known = u.Input-c.miss.value, true
		}
		if !u.HasInput() || c.miss.value > u.Input || hit != u.Input-c.miss.value {
			conflict = true
		}
	}
	if conflict || known && (!u.HasInput() || hit < 0 || hit > u.Input) {
		u.CacheKnown = false
		u.CacheInvalid = true
	} else if c.incomplete && !u.CacheKnown {
		// Keep input/output and independent SDK reports. Neither a native
		// discount nor an explicit zero is reliable across a gap.
		return u
	} else if known {
		if c.publishCache {
			u.Cached = hit
			u.CacheKnown = true
		} else if c.additive {
			u.SetPricingCache(hit)
		}
	}
	return u
}

// Additive opts this attempt into the provider's total = input + output contract,
// independently of the optional raw observation window.
func (c *Capture) Additive() {
	if c != nil {
		c.mu.Lock()
		c.additive = true
		c.mu.Unlock()
	}
}

// SDK belongs to one attempt. Integer SDK fields lose presence information.
// Ignore zero here. Only the wire can prove an explicit zero.
type SDK struct {
	input, output, total, hit counter
	seen                      bool
}

func (s *SDK) Observe(input, output, total, cached int) {
	s.seen = true
	s.input.nonzero(input)
	s.output.nonzero(output)
	s.total.nonzero(total)
	s.hit.nonzero(cached)
}
func (v *counter) nonzero(n int) {
	if n != 0 {
		x := int64(n)
		v.add(&x)
	}
}
func (c *Capture) Settle(s SDK) *metrics.Usage {
	if !s.seen {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.input.merge(s.input)
	c.output.merge(s.output)
	if c.additive {
		c.reported.merge(s.total)
	}
	return c.merge(&metrics.Usage{Cached: s.hit.value, CacheKnown: s.hit.present, CacheInvalid: s.hit.invalid})
}

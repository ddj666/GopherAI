package metrics

import "math"

// Cache totals are weighted by confirmed input tokens only.
type cacheTotals struct {
	known, zero, invalid int
	hit, input           int64
}

func (c *cacheTotals) add(u *Usage) {
	if u == nil {
		return
	}
	if u.CacheInvalid || u.Cached < 0 || u.Cached > u.Input {
		c.invalid++
		return
	}
	if !u.HasInput() || !u.CacheKnown {
		return
	}
	if u.Input > math.MaxInt64-c.input {
		c.invalid++
		return
	}
	c.known++
	if u.Cached == 0 {
		c.zero++
	}
	c.hit += u.Cached
	c.input += u.Input
}
func (c cacheTotals) fields(dst map[string]any, calls int, input int64) {
	dst["cache_known_calls"] = c.known
	dst["cache_zero_hit_calls"] = c.zero
	dst["cache_invalid_calls"] = c.invalid
	dst["cache_unknown_calls"] = calls - c.known - c.invalid
	dst["cache_observed_hit_tokens"] = c.hit
	dst["cache_observed_miss_tokens"] = c.input - c.hit
	dst["cache_observed_input_tokens"] = c.input
	dst["observed_input_tokens"] = input
	if c.input > 0 {
		dst["cache_hit_rate"] = float64(c.hit) / float64(c.input)
	}
	if calls > 0 {
		dst["cache_call_coverage_rate"] = float64(c.known) / float64(calls)
	}
	if input > 0 {
		dst["cache_coverage_rate"] = float64(c.input) / float64(input)
	}
	if calls > 0 && calls == c.known {
		dst["cache_hit_tokens"] = c.hit
		dst["cache_miss_tokens"] = c.input - c.hit
	}
}

func (m *Chat) Prefix(stage ModelStage, change string, estimate int) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.prefix) < 32 {
		m.prefix = append(m.prefix, map[string]any{"stage": stageKeys[stage], "change": change, "shared_message_estimate": estimate})
	}
}

package metrics

import (
	"context"
	"errors"
	"sync"
	"time"
)

type ModelDetail struct {
	price         quote
	pricing       pricingCache
	LogicalCallNo int    `json:"logical_call_no"`
	Stage         string `json:"stage"`
	Attempt       int    `json:"attempt"`
	Submitted     bool   `json:"submitted"`
	State         string `json:"state"`
	Queue         *int64 `json:"queue_ms"`
	Elapsed       int64  `json:"elapsed_ms"`
	Input         *int64 `json:"input_tokens"`
	Output        *int64 `json:"output_tokens"`
	Hit           *int64 `json:"cache_hit_tokens"`
	Miss          *int64 `json:"cache_miss_tokens"`
	CacheInvalid  bool   `json:"cache_invalid,omitempty"`
}
type Attempt struct {
	meter *Chat
	start time.Time
	row   ModelDetail
	once  sync.Once
}

func (m *Chat) NextLogical() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logical++
	return m.logical
}
func (m *Chat) StartAttempt(stage ModelStage, call, n int) *Attempt {
	return &Attempt{meter: m, start: time.Now(), row: ModelDetail{LogicalCallNo: call, Stage: stageKeys[stage], Attempt: n}}
}
func (a *Attempt) Wait(d time.Duration) {
	ms := d.Milliseconds()
	a.row.Queue = &ms
	a.meter.Gateway("wait", d)
}

// A stream belongs to the pump after opening. It settles on EOF, close or
// cancellation, independently of the duration of the Stream call.
func (a *Attempt) Finish(u *Usage, err error, submitted bool) {
	if a.meter == nil {
		return
	}
	a.once.Do(func() {
		r := a.row
		r.Submitted = submitted
		r.Elapsed = time.Since(a.start).Milliseconds()
		switch {
		case errors.Is(err, context.Canceled):
			r.State = "cancelled"
		case errors.Is(err, context.DeadlineExceeded):
			r.State = "timeout"
		case !submitted:
			r.State = "rejected"
		case err != nil:
			r.State = "failed"
		default:
			r.State = "completed"
		}
		if u != nil {
			in, out, hit, miss := u.Input, u.Output, u.Cached, u.Input-u.Cached
			if u.HasInput() {
				r.Input = &in
			}
			if u.HasOutput() {
				r.Output = &out
			}
			r.pricing = u.pricing
			r.CacheInvalid = u.CacheInvalid || hit < 0 || hit > in
			if u.HasInput() && u.CacheKnown && !r.CacheInvalid {
				r.Hit, r.Miss = &hit, &miss
			}
		}
		a.meter.mu.Lock()
		defer a.meter.mu.Unlock()
		a.meter.modelDetails = append(a.meter.modelDetails, r)
	})
}

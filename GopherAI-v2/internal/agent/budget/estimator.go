package budget

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/history"
	"context"
	"encoding/json"
	"github.com/cloudwego/eino/schema"
	"sync"
)

// Only immutable values are keys. Never retain mutable model messages or
// serialize a map twice just to find out whether a cache entry changed.
type callKey struct {
	id, kind, name, args string
	index                int
	indexed              bool
}
type estimator struct {
	hits   int
	mu     sync.Mutex
	text   map[string]int
	calls  map[callKey]int
	stored int
}

const maxEstimateBytes = 1 << 20

func (e *estimator) count(text string) int {
	if e == nil || len(text) < 64 {
		return history.EstimateTokens(text)
	}
	if n, ok := e.text[text]; ok {
		e.hits++
		return n
	}
	n := history.EstimateTokens(text)
	if len(e.text) < 512 && len(text) <= maxEstimateBytes-e.stored {
		if e.text == nil {
			e.text = make(map[string]int)
		}
		e.text[text] = n
		e.stored += len(text)
	}
	return n
}
func (e *estimator) toolCalls(calls []schema.ToolCall) int {
	// Extras may contain arbitrary mutable data. Multiple calls need a single
	// JSON encoding to preserve the existing byte layout and rounding.
	if e != nil && len(calls) == 1 && len(calls[0].Extra) == 0 {
		c := calls[0]
		k := callKey{id: c.ID, kind: c.Type, name: c.Function.Name, args: c.Function.Arguments}
		if c.Index != nil {
			k.index = *c.Index
			k.indexed = true
		}
		if n, ok := e.calls[k]; ok {
			e.hits++
			return n
		}
		raw, _ := json.Marshal(calls)
		n := history.EstimateTokens(string(raw))
		if len(e.calls) < 128 && len(raw) <= maxEstimateBytes-e.stored {
			if e.calls == nil {
				e.calls = make(map[callKey]int)
			}
			e.calls[k] = n
			e.stored += len(raw)
		}
		return n
	}
	raw, _ := json.Marshal(calls)
	return e.count(string(raw))
}
func estimates(ctx context.Context) *estimator {
	if l, ok := ctx.Value(ledgerKey{}).(*ledger); ok {
		return &l.estimator
	}
	return nil
}

// EstimateFor reuses raw contributions only. Rounding happens once per input.
func EstimateFor(ctx context.Context, messages []*schema.Message) (int, int) {
	mtr := metrics.From(ctx)
	mtr.Count(metrics.EstimateCalls, 1)
	if len(messages) == 1 {
		m := messages[0]
		if m != nil && len(m.Content) < 64 && len(m.MultiContent) == 0 && len(m.ToolCalls) == 0 {
			return Estimate(messages)
		}
	}
	e := estimates(ctx)
	if e == nil {
		return Estimate(messages)
	}
	e.mu.Lock()
	before := e.hits
	tokens, images := e.estimate(messages)
	hits := e.hits - before
	e.mu.Unlock()
	mtr.Count(metrics.EstimateReused, hits)
	return tokens, images
}

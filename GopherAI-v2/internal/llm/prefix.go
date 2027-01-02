package llm

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"sync"

	"GopherAI/common/metrics"
	"GopherAI/config"
	"github.com/cloudwego/eino/schema"
)

type prefixKey struct{}
type segment struct {
	key      [32]byte
	kind     string
	estimate int
}
type trace struct {
	mu       sync.Mutex
	previous []segment
	estimate func([]*schema.Message) (int, int)
}

// WithPrefixTrace keeps only fingerprints of the preceding input for this run.
// It neither crosses chat requests nor exposes fingerprints in metrics.
func WithPrefixTrace(ctx context.Context, estimate func([]*schema.Message) (int, int)) context.Context {
	if !config.AgentSettings().PrefixCache.Diagnostics {
		return ctx
	}
	return context.WithValue(ctx, prefixKey{}, &trace{estimate: estimate})
}

func segmentKind(m *schema.Message) string {
	switch {
	case len(m.MultiContent) > 0:
		return "image"
	case m.Role == schema.Tool:
		return "result"
	case len(m.ToolCalls) > 0:
		return "calls"
	case strings.HasPrefix(m.Content, "早期摘要"):
		return "summary"
	case strings.HasPrefix(m.Content, "会话记忆"):
		return "memory"
	case m.Role == schema.System:
		return "system"
	default:
		return "dialogue"
	}
}

func observePrefix(ctx context.Context, stage metrics.ModelStage, messages []*schema.Message, tools []*schema.ToolInfo) {
	tr, _ := ctx.Value(prefixKey{}).(*trace)
	if tr == nil || stage == metrics.Summary || stage == metrics.ImageDescription {
		return
	}
	next := make([]segment, 0, 1+len(messages))
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	for _, t := range tools {
		params, err := t.ToJSONSchema()
		if err != nil || enc.Encode([]any{t.Name, t.Desc, params}) != nil {
			return
		}
	}
	next = append(next, segment{key: [32]byte(hash.Sum(nil)), kind: "tools"})
	for _, m := range messages {
		// Image bytes and arbitrary provider metadata are deliberately excluded.
		if m == nil || len(m.MultiContent) > 0 {
			tr.mu.Lock()
			tr.previous = nil
			tr.mu.Unlock()
			metrics.From(ctx).Prefix(stage, "image", 0)
			return
		}
		hash.Reset()
		if enc.Encode([]any{m.Role, m.Content, m.ToolCallID, m.ToolCalls, m.Name}) != nil {
			return
		}
		n, _ := tr.estimate([]*schema.Message{m})
		next = append(next, segment{[32]byte(hash.Sum(nil)), segmentKind(m), n})
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	kind, n := difference(tr.previous, next)
	tr.previous = next
	metrics.From(ctx).Prefix(stage, kind, n)
}

func difference(prev, next []segment) (string, int) {
	if len(prev) == 0 {
		return "initial", 0
	}
	n := 0
	for i, s := range next {
		if i >= len(prev) {
			return "append", n
		}
		if s.key != prev[i].key {
			return s.kind, n
		}
		n += s.estimate
	}
	if len(prev) > len(next) {
		return "shorter", n
	}
	return "same", n
}

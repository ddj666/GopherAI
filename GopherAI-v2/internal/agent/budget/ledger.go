package budget

import (
	"GopherAI/common/metrics"
	"context"
	"errors"
	"log"
	"sync"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

var ErrLimit = errors.New("本轮上下文或调用额度不足，请缩短问题或分步提问。")

type ledgerKey struct{}
type ledger struct {
	mu                sync.Mutex
	id                string
	policy            Policy
	input, output     int
	trimmed, toolTrim int
}

func Start(ctx context.Context, id, question string) context.Context {
	return context.WithValue(ctx, ledgerKey{}, &ledger{id: id, policy: For(question)})
}

func Ensure(ctx context.Context, id, question string) context.Context {
	if ctx.Value(ledgerKey{}) != nil {
		return ctx
	}
	return Start(ctx, id, question)
}

func RecordTrim(ctx context.Context, n int) {
	if l, ok := ctx.Value(ledgerKey{}).(*ledger); ok {
		l.mu.Lock()
		l.trimmed += max(0, n)
		l.mu.Unlock()
	}
}

func (l *ledger) available(stage metrics.ModelStage, cap int) (int, int) {
	p := l.policy
	out := p.limit(stage)
	if cap > 0 {
		out = min(out, cap)
	}
	remaining := p.Input - l.input
	allowance := p.Output - l.output
	if stage == metrics.ToolDecision || stage == metrics.ImageDescription {
		// Keep a full final prompt and answer available even during concurrent image calls.
		remaining -= max(0, p.Context-p.Safety-p.Answer)
		allowance -= p.Answer
	}
	if out > allowance {
		return -1, out
	}
	return min(remaining, p.Context-p.Safety-out), out
}

// Admit receives the final tool set from the model adapter.
func Admit(ctx context.Context, stage metrics.ModelStage, msgs []*schema.Message, defs []*schema.ToolInfo, opts []model.Option) ([]model.Option, func(*metrics.Usage), func(), error) {
	return Hold(WithTools(ctx, defs), stage, msgs, opts)
}

// Hold returns mutually exclusive settlement and pre-submission rollback callbacks.
func Hold(ctx context.Context, stage metrics.ModelStage, messages []*schema.Message, options []model.Option) ([]model.Option, func(*metrics.Usage), func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	l, _ := ctx.Value(ledgerKey{}).(*ledger)
	if l == nil {
		l = &ledger{policy: For("")}
	}
	if !l.policy.Enabled {
		return options, func(*metrics.Usage) {}, func() {}, nil
	}
	in, images := Estimate(messages)
	tools, _ := ctx.Value(definitionsKey{}).(int)
	if stage == metrics.Summary || stage == metrics.ImageDescription {
		tools = 0
	}
	in += tools
	cap := 0
	if requested := model.GetCommonOptions(&model.Options{}, options...).MaxTokens; requested != nil {
		cap = *requested
	}
	l.mu.Lock()
	limit, out := l.available(stage, cap)
	if _, ok := ctx.Value(planningKey{}).(bool); ok && stage == metrics.ToolDecision {
		target := 2048
		if cap > 0 {
			target = min(cap, target)
		}
		limit = min(limit, l.policy.Context-l.policy.Safety-target)
		if l.policy.Output-l.output < target+l.policy.Answer {
			limit = -1
		}
		out = target
	}
	if in > limit {
		l.mu.Unlock()
		log.Printf("agent_budget execution=%s stage=%s rejected=true estimate=%d available=%d", l.id, stageName(stage), in, limit)
		return nil, nil, nil, ErrLimit
	}
	l.input += in
	l.output += out
	before := in + l.trimmed + l.toolTrim
	if stage == metrics.ImageDescription {
		before = in
	}
	l.mu.Unlock()
	var once sync.Once
	finish := func(u *metrics.Usage) {
		once.Do(func() {
			actualIn, actualOut, cached := -1, -1, -1
			ratio := -1.0
			l.mu.Lock()
			if u != nil && u.Input > 0 {
				actualIn, actualOut = int(u.Input), int(u.Output)
				if u.CacheKnown {
					cached = int(u.Cached)
				}
				l.input += actualIn - in
				l.output += actualOut - out
				ratio = float64(actualIn) / float64(max(1, in))
			}
			totalIn, totalOut := l.input, l.output
			l.mu.Unlock()
			metrics.From(ctx).Compression(before - in)
			log.Printf("agent_budget execution=%s stage=%s model=deepseek-flash estimated_only=%t before=%d estimate=%d compressed=%t tools=%d images=%d max_output=%d actual_input=%d actual_output=%d cached=%d ratio=%.3f cumulative_input=%d cumulative_output=%d", l.id, stageName(stage), actualIn < 0, before, in, before > in, tools, images, out, actualIn, actualOut, cached, ratio, totalIn, totalOut)
		})
	}
	undo := func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.input -= in
			l.output -= out
		})
	}
	return append(options, model.WithMaxTokens(out)), finish, undo, nil
}

func stageName(s metrics.ModelStage) string {
	switch s {
	case metrics.ToolDecision:
		return "decision"
	case metrics.ImageDescription:
		return "image"
	case metrics.Summary:
		return "summary"
	case metrics.AnswerFallback:
		return "fallback"
	default:
		return "final"
	}
}

// Room is advisory for compaction. Reserve repeats the check atomically.
func Room(ctx context.Context, stage metrics.ModelStage) int {
	l, _ := ctx.Value(ledgerKey{}).(*ledger)
	if l == nil || !l.policy.Enabled {
		return 1 << 30
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	limit, _ := l.available(stage, 0)
	tools, _ := ctx.Value(definitionsKey{}).(int)
	return limit - tools
}

func RecordToolTrim(ctx context.Context, n int) {
	if l, ok := ctx.Value(ledgerKey{}).(*ledger); ok {
		l.mu.Lock()
		l.toolTrim = max(0, n)
		l.mu.Unlock()
	}
}

// Upgrade increases the ceiling without clearing previous reservations.
func Upgrade(ctx context.Context, input, output int) {
	l, _ := ctx.Value(ledgerKey{}).(*ledger)
	if l == nil {
		return
	}
	if input <= 0 {
		input = 160000
	}
	if output <= 0 {
		output = 20000
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.policy.Input = max(l.policy.Input, input)
	l.policy.Output = max(l.policy.Output, output)
}

type planningKey struct{}

func Planning(ctx context.Context) context.Context {
	return context.WithValue(ctx, planningKey{}, true)
}

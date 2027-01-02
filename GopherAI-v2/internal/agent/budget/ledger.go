package budget

import (
	"GopherAI/common/metrics"
	"context"
	"errors"
	"log"
	"math"
	"sync"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

var ErrLimit = errors.New("本轮上下文或调用额度不足，请缩短问题或分步提问。")

type ledgerKey struct{}
type ledger struct {
	estimator         estimator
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
	in, images := EstimateFor(ctx, messages)
	tools := toolCost(ctx, stage)
	in += tools
	cap := outputCap(options)
	l.mu.Lock()
	limit, out := l.available(ctx, stage, cap)
	if in > limit {
		l.mu.Unlock()
		metrics.From(ctx).Count(metrics.BudgetRejected, 1)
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
			if u.HasInput() {
				actualIn = int(u.Input)
				if u.CacheKnown {
					cached = int(u.Cached)
				}
				l.input = settledCount(l.input, in, u.Input)

				ratio = float64(actualIn) / float64(max(1, in))
			}
			if u.HasOutput() {
				actualOut = int(u.Output)
				l.output = settledCount(l.output, out, u.Output)
			}
			totalIn, totalOut := l.input, l.output
			l.mu.Unlock()
			metrics.From(ctx).Compression(before - in)
			log.Printf("agent_budget execution=%s stage=%s model=deepseek-flash estimated_only=%t before=%d estimate=%d compressed=%t tools=%d images=%d max_output=%d actual_input=%d actual_output=%d cached=%d ratio=%.3f cumulative_input=%d cumulative_output=%d", l.id, stageName(stage), actualIn < 0 || actualOut < 0, before, in, before > in, tools, images, out, actualIn, actualOut, cached, ratio, totalIn, totalOut)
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

func settledCount(total, reserved int, actual int64) int {
	base := total - reserved
	if actual > int64(math.MaxInt-base) {
		return math.MaxInt
	}
	return base + int(actual)
}
func stageName(s metrics.ModelStage) string {
	switch s {
	case metrics.ToolDecision:
		return "decision"
	case metrics.ImageDescription:
		return "image"
	case metrics.Summary:
		return "summary"
	case metrics.AnswerReview:
		return "review"
	case metrics.AnswerFallback:
		return "fallback"
	default:
		return "final"
	}
}

// Room is advisory for compaction. Hold repeats the check atomically.
func Room(ctx context.Context, stage metrics.ModelStage, options ...model.Option) int {
	l, _ := ctx.Value(ledgerKey{}).(*ledger)
	if l == nil || !l.policy.Enabled {
		return 1 << 30
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	limit, _ := l.available(ctx, stage, outputCap(options))
	return limit - toolCost(ctx, stage)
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

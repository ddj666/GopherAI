package budget

import (
	"GopherAI/common/metrics"
	"context"
	"github.com/cloudwego/eino/components/model"
)

func toolCost(ctx context.Context, stage metrics.ModelStage) int {
	if stage == metrics.Summary || stage == metrics.ImageDescription {
		return 0
	}
	n, _ := ctx.Value(definitionsKey{}).(int)
	return n
}
func outputCap(options []model.Option) int {
	if len(options) == 0 {
		return 0
	}
	if requested := model.GetCommonOptions(&model.Options{}, options...).MaxTokens; requested != nil {
		return *requested
	}
	return 0
}

// Both callers hold the ledger lock. Room never reserves; Hold repeats the
// calculation after acquiring the gateway slot, against the latest balance.
func (l *ledger) available(ctx context.Context, stage metrics.ModelStage, cap int) (int, int) {
	p := l.policy
	out := p.limit(stage)
	if planning, _ := ctx.Value(planningKey{}).(bool); planning && stage == metrics.ToolDecision {
		out = 2048
	}
	if cap > 0 {
		out = min(out, cap)
	}
	if l.input > p.Input || l.output > p.Output {
		return -1, out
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

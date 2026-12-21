package budget

import (
	"GopherAI/common/metrics"
	"GopherAI/config"
	"GopherAI/internal/agent/history"
	"context"
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino/schema"
)

type Policy struct {
	Enabled                                         bool
	Context, Safety, Answer, Input, Output, Summary int
}

func positive(n, fallback int) int {
	if n <= 0 || n > 10000000 {
		return fallback
	}
	return n
}

func For(question string) Policy {
	settings := config.AgentSettings()
	c := settings.Budget
	answer := positive(c.OutputReserve, 3500)
	for _, term := range []string{"完整代码", "完整的代码", "长篇", "完整文档", "完整的文档"} {
		if strings.Contains(question, term) {
			answer = max(answer, positive(c.LongOutputTokens, 6000))
			break
		}
	}
	return Policy{Enabled: settings.BudgetEnabled == nil || *settings.BudgetEnabled,
		Context: positive(c.ContextTokens, history.TokenBudget), Safety: positive(c.SafetyReserve, 1500),
		Answer: answer, Input: positive(c.NormalInputTokens, 96000), Output: positive(c.NormalOutputTokens, 12000), Summary: positive(c.SummaryOutputTokens, 3500)}
}

func (p Policy) limit(stage metrics.ModelStage) int {
	switch stage {
	case metrics.ToolDecision:
		return 1024
	case metrics.ImageDescription:
		return 512
	case metrics.Summary:
		return p.Summary
	default:
		return p.Answer
	}
}

// Leave room for instructions, definitions and evidence before fixing the history boundary.
func (p Policy) HistoryLimit() int {
	if !p.Enabled {
		return 1 << 30
	}
	return max(0, min(p.Context-p.Safety-p.Answer, p.Input)-8000)
}

func Estimate(messages []*schema.Message) (tokens, images int) {
	for _, m := range messages {
		if m == nil {
			continue
		}
		tokens += 8 + history.EstimateTokens(m.Content) + history.EstimateTokens(m.ToolCallID) + history.EstimateTokens(m.Name)
		if len(m.ToolCalls) > 0 {
			raw, _ := json.Marshal(m.ToolCalls)
			tokens += history.EstimateTokens(string(raw))
		}
		for _, part := range m.MultiContent {
			tokens += history.EstimateTokens(part.Text)
			if part.ImageURL != nil {
				images++
			}
		}
	}
	return (tokens*115+99)/100 + 1500*images, images
}

type definitionsKey struct{}

func WithTools(ctx context.Context, tools []*schema.ToolInfo) context.Context {
	total := 0
	for _, t := range tools {
		params, err := t.ToJSONSchema()
		raw, marshalErr := json.Marshal([]any{t.Name, t.Desc, params})
		if err != nil || marshalErr != nil {
			total = 1 << 30
			break
		}
		total += 24 + history.EstimateTokens(string(raw))
	}
	return context.WithValue(ctx, definitionsKey{}, (total*115+99)/100)
}

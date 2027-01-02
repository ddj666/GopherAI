package llm

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/llm/observation"

	"context"
	"log"
	"math"
	"strings"
	"unicode"

	"github.com/cloudwego/eino/components/model"

	"github.com/cloudwego/eino/schema"
)

func LogSettlement(requestID, stage string, u *metrics.Usage) {
	if u == nil {
		return
	}
	if !u.HasInput() || !u.HasOutput() {
		log.Printf("auto chat request=%s stage=%s eino_usage_incomplete=true", requestID, stage)
		return
	}
	if !u.CacheKnown {
		log.Printf("auto chat request=%s stage=%s prompt_tokens=%d eino_cache_known=false completion_tokens=%d", requestID, stage, u.Input, u.Output)
		return
	}
	log.Printf("auto chat request=%s stage=%s prompt_tokens=%d cached_tokens=%d cache_miss_tokens=%d completion_tokens=%d", requestID, stage, u.Input, u.Cached, u.Input-u.Cached, u.Output)
}

func observeSDK(s *observation.SDK, m *schema.Message) {
	if m != nil && m.ResponseMeta != nil && m.ResponseMeta.Usage != nil {
		u := m.ResponseMeta.Usage
		s.Observe(u.PromptTokens, u.CompletionTokens, u.TotalTokens, u.PromptTokenDetails.CachedTokens)
	}
}

func ModelUsage(message *schema.Message) *metrics.Usage {
	if message == nil || message.ResponseMeta == nil || message.ResponseMeta.Usage == nil {
		return nil
	}
	usage := message.ResponseMeta.Usage
	if usage.PromptTokens < 0 || usage.CompletionTokens < 0 {
		return nil
	}
	cached := usage.PromptTokenDetails.CachedTokens
	return &metrics.Usage{
		InputKnown: usage.PromptTokens > 0, OutputKnown: usage.CompletionTokens > 0, Input: int64(usage.PromptTokens), Output: int64(usage.CompletionTokens), Cached: int64(cached),
		// EINO exposes this counter as an int, so absent and explicit zero are indistinguishable.
		CacheKnown: cached > 0 && cached <= usage.PromptTokens,
	}
}

// PromptCount preserves the legacy conversation column's unknown sentinel.
func PromptCount(usage *metrics.Usage) int {
	if !usage.HasInput() || usage.Input > math.MaxInt {
		return 0
	}
	return int(usage.Input)
}

// SelectedPrompt distinguishes a wire-confirmed zero while composing an
// answer. The legacy history column reserves zero for unknown, so collapse
// both representations at the Runner boundary only.
func SelectedPrompt(u *metrics.Usage) int {
	if u.HasInput() && u.Input == 0 {
		return -1
	}
	return PromptCount(u)
}
func WithReview(answer int, review *metrics.Usage) int {
	if answer == 0 || !review.HasInput() || review.Input > int64(math.MaxInt-max(0, answer)) {
		return 0
	}
	if review.Input == 0 {
		return answer
	}
	return max(0, answer) + int(review.Input)
}

func Generate(ctx context.Context, stage metrics.ModelStage, llm model.ToolCallingChatModel, messages []*schema.Message, options ...model.Option) (*schema.Message, error) {
	return llm.Generate(context.WithValue(ctx, stageKey{}, stage), messages, options...)
}

// HasVisibleContent checks presence only. Preserve the original bytes
// (including indentation and joiners) once any content arrives.
func HasVisibleContent(text string) bool {
	return strings.IndexFunc(text, func(r rune) bool { return !unicode.IsSpace(r) && !unicode.Is(unicode.Cf, r) }) >= 0
}

// CompleteText is shared by final generation, fallback and decision reuse.
func CompleteText(m *schema.Message) bool {
	return m != nil && m.ResponseMeta != nil && m.ResponseMeta.FinishReason == "stop" && len(m.ToolCalls) == 0 && HasVisibleContent(m.Content)
}

func IncompleteReply(msg *schema.Message) bool {
	if msg.ResponseMeta == nil {
		return false
	}
	reason := msg.ResponseMeta.FinishReason
	return reason != "" && reason != "stop"
}

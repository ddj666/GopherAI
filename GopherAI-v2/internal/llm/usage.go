package llm

import (
	"GopherAI/common/metrics"

	"context"
	"log"

	"github.com/cloudwego/eino/components/model"

	"github.com/cloudwego/eino/schema"
)

// PromptTokensOf 取一次模型调用的真实输入 token 数，取不到时返回 0。
func PromptTokensOf(message *schema.Message) int {
	if message == nil || message.ResponseMeta == nil || message.ResponseMeta.Usage == nil {
		return 0
	}
	return message.ResponseMeta.Usage.PromptTokens
}

// LogUsage 记录一次模型调用的 token 用量和缓存命中情况。
// eino 只透出 OpenAI 标准的 prompt_tokens_details.cached_tokens，
// DeepSeek 独有的 prompt_cache_miss_tokens 落在底层 ExtraFields 里被丢弃，
// 所以未命中数用 prompt_tokens 减去 cached_tokens 推算。
func LogUsage(requestID, stage string, message *schema.Message) {
	if message == nil || message.ResponseMeta == nil || message.ResponseMeta.Usage == nil {
		return
	}
	usage := message.ResponseMeta.Usage
	cached := usage.PromptTokenDetails.CachedTokens
	if cached <= 0 || cached > usage.PromptTokens {
		log.Printf("auto chat request=%s stage=%s prompt_tokens=%d cache_known=false completion_tokens=%d", requestID, stage, usage.PromptTokens, usage.CompletionTokens)
		return
	}
	missed := usage.PromptTokens - cached
	log.Printf("auto chat request=%s stage=%s prompt_tokens=%d cached_tokens=%d cache_miss_tokens=%d completion_tokens=%d",
		requestID, stage, usage.PromptTokens, cached, missed, usage.CompletionTokens)
}

func ModelUsage(message *schema.Message) *metrics.Usage {
	if message == nil || message.ResponseMeta == nil || message.ResponseMeta.Usage == nil {
		return nil
	}
	usage := message.ResponseMeta.Usage
	if usage.PromptTokens <= 0 {
		return nil
	}
	cached := usage.PromptTokenDetails.CachedTokens
	return &metrics.Usage{
		Input: int64(usage.PromptTokens), Output: int64(usage.CompletionTokens), Cached: int64(cached),
		// EINO exposes this counter as an int, so absent and explicit zero are indistinguishable.
		CacheKnown: cached > 0 && cached <= usage.PromptTokens,
	}
}

func Generate(ctx context.Context, stage metrics.ModelStage, llm model.ToolCallingChatModel, messages []*schema.Message, options ...model.Option) (*schema.Message, error) {
	return llm.Generate(context.WithValue(ctx, stageKey{}, stage), messages, options...)
}

func IncompleteReply(msg *schema.Message) bool {
	if msg.ResponseMeta == nil {
		return false
	}
	reason := msg.ResponseMeta.FinishReason
	return reason != "" && reason != "stop"
}

package chat

import (
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/llm"
	"context"
	"errors"
	"os"
)

func failure(ctx context.Context, err error, image bool) Outcome {
	out := Outcome{Status: chat.Failed, Code: chat.GenerationFailed, Message: replyFailed}
	switch {
	case image && errors.Is(err, os.ErrNotExist), errors.Is(err, chat.ErrImageNotFound):
		out.Code, out.Message = chat.ImageMissing, chat.ErrImageNotFound.Error()
	case errors.Is(err, budget.ErrLimit):
		out.Code, out.Message = chat.BudgetExceeded, budget.ErrLimit.Error()
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		out.Code, out.Message = chat.RequestTimeout, "回答生成超时，请重试。"
	case errors.Is(err, llm.ErrModelTimeout):
		out.Code, out.Message = chat.ModelTimeout, "模型响应超时，请稍后重试。"
	case errors.Is(err, context.Canceled):
		out.Code, out.Message = chat.GenerationInterrupted, "回答生成中断，请重新生成。"
	default:
		switch llm.ClassifyProvider(err) {
		case llm.ProviderAuth:
			out.Code, out.Message = chat.ModelAuthFailed, "模型服务授权异常，请联系管理员。"
		case llm.ProviderQuota:
			out.Code, out.Message = chat.ModelQuotaExceeded, "模型服务额度不足，请联系管理员。"
		case llm.ProviderLimited:
			out.Code, out.Message = chat.ModelRateLimited, "当前请求较多，请稍后重试。"
		case llm.ProviderUnavailable:
			out.Code, out.Message = chat.ModelUnavailable, "模型服务暂时不可用，请稍后重试。"
		}
	}
	return out
}

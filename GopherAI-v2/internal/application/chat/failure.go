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
	}
	return out
}

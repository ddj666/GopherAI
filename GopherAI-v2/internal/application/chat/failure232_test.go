package chat

import (
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/llm"
	"context"
	"os"
	"testing"
	"time"
)

func TestV232FailureCodes(t *testing.T) {
	for e, code := range map[error]string{budget.ErrLimit: chat.BudgetExceeded, os.ErrNotExist: chat.ImageMissing, context.Canceled: chat.GenerationInterrupted, llm.ErrModelTimeout: chat.ModelTimeout, context.DeadlineExceeded: chat.GenerationFailed} {
		if got := failure(t.Context(), e, true); got.Code != code {
			t.Fatal(got)
		}
	}
	expired, end := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer end()
	if got := failure(expired, llm.ErrModelTimeout, false); got.Code != chat.RequestTimeout {
		t.Fatal(got)
	}
}

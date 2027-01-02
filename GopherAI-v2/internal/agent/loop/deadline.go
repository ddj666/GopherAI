package loop

import (
	"GopherAI/internal/agent/executor"
	"context"
	"time"
)

// Derive once from the original request. Planning and retries cannot renew this lease.
func workContext(ctx context.Context, reserve int) (context.Context, context.CancelFunc) {
	if end, ok := ctx.Deadline(); ok {
		return context.WithDeadlineCause(ctx, end.Add(-time.Duration(positive(reserve, 20))*time.Second), executor.ErrWorkDeadline)
	}
	return context.WithCancel(ctx)
}

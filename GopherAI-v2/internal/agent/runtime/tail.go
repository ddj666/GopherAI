package runtime

import "context"

type boundaryKey struct{}
type boundary struct {
	ready     func()
	transport context.Context
}

// WithCandidateBoundary separates local verification from optional inference.
// A review always remains cancellable by both generation and transport.
func WithCandidateBoundary(ctx context.Context, ready func(), transport context.Context) context.Context {
	return context.WithValue(ctx, boundaryKey{}, boundary{ready, transport})
}
func candidateReady(ctx context.Context) {
	if b, ok := ctx.Value(boundaryKey{}).(boundary); ok && b.ready != nil && ctx.Err() == nil {
		b.ready()
	}
}
func reviewContext(ctx context.Context) (context.Context, func()) {
	b, ok := ctx.Value(boundaryKey{}).(boundary)
	if !ok || b.transport == nil {
		return ctx, func() {}
	}
	child, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(b.transport, cancel)
	if b.transport.Err() != nil {
		cancel()
	}
	return child, func() { stop(); cancel() }
}

package chat

import (
	"GopherAI/internal/agent/runtime"
	"context"
	"sync/atomic"
)

type wireKey struct{}

// WithStreamTransport identifies the HTTP request whose lifetime is tied
// to the peer. Background callers and other cancellation causes stay strict.
func WithStreamTransport(wire context.Context) context.Context {
	return context.WithValue(wire, wireKey{}, wire)
}

type streamTail struct {
	parent, wire context.Context
	sealed       atomic.Bool
}

func (t *streamTail) disconnected() bool {
	return t != nil && t.sealed.Load() && context.Cause(t.wire) == context.Canceled && context.Cause(t.parent) == context.Canceled
}

// Keep the original deadline. Until the pump has been joined, transport
// cancellation cancels the work as usual. Stop and lease loss cancel the
// Generation below this bridge, even during the bounded local tail.
func streamContext(parent context.Context) (context.Context, *streamTail, func()) {
	wire, _ := parent.Value(wireKey{}).(context.Context)
	deadline, bounded := parent.Deadline()
	if wire == nil || !bounded || parent.Err() != nil {
		return parent, nil, func() {}
	}
	t := &streamTail{parent: parent, wire: wire}
	work, cancel := context.WithDeadline(context.WithoutCancel(parent), deadline)
	stop := context.AfterFunc(parent, func() {
		if !t.disconnected() {
			cancel()
		}
	})
	ready := func() {
		if t.sealed.Load() {
			return
		}
		if parent.Err() != nil {
			cancel()
			return
		}
		t.sealed.Store(true)
	}
	ctx := runtime.WithCandidateBoundary(work, ready, wire)
	return ctx, t, func() { stop(); cancel() }
}

package deepseek

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"

	"GopherAI/common/metrics"
	"GopherAI/internal/llm/observation"
)

// A trace belongs to one RoundTrip. Hooks can run concurrently, even after
// RoundTrip returns. No request, address or raw error is stored in the trace.
type attemptTrace struct {
	mu                                     sync.Mutex
	row                                    metrics.HTTPAttempt
	get, dns, connect, tls, wrote, headers time.Time
	finished                               bool
}

func elapsed(from time.Time) *int64 {
	if from.IsZero() {
		return nil
	}
	ms := time.Since(from).Milliseconds()
	return &ms
}

func (t *attemptTrace) snapshot() metrics.HTTPAttempt {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.row
}

func (t *attemptTrace) hooks() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		GetConn: func(string) {
			t.mu.Lock()
			t.get = time.Now()
			t.dns, t.connect, t.tls, t.wrote = time.Time{}, time.Time{}, time.Time{}, time.Time{}
			t.row = metrics.HTTPAttempt{State: "pending"}
			t.mu.Unlock()
		},
		GotConn: func(info httptrace.GotConnInfo) {
			t.mu.Lock()
			reused := info.Reused
			t.row.Wait, t.row.Reused = elapsed(t.get), &reused
			// A speculative dial may have run while an idle connection became free.
			if reused {
				t.row.DNS, t.row.Connect, t.row.TLS = nil, nil, nil
			}
			t.mu.Unlock()
		},
		DNSStart: func(httptrace.DNSStartInfo) { t.mu.Lock(); t.dns = time.Now(); t.mu.Unlock() },
		DNSDone: func(httptrace.DNSDoneInfo) {
			t.mu.Lock()
			if t.row.Reused == nil {
				t.row.DNS = elapsed(t.dns)
			}
			t.mu.Unlock()
		},
		ConnectStart: func(string, string) {
			t.mu.Lock()
			if t.connect.IsZero() {
				t.connect = time.Now()
			}
			t.mu.Unlock()
		},
		ConnectDone: func(_, _ string, err error) {
			t.mu.Lock()
			if t.row.Reused == nil && err == nil && t.row.Connect == nil {
				t.row.Connect = elapsed(t.connect)
			}
			t.mu.Unlock()
		},
		TLSHandshakeStart: func() { t.mu.Lock(); t.tls = time.Now(); t.mu.Unlock() },
		TLSHandshakeDone: func(tls.ConnectionState, error) {
			t.mu.Lock()
			if t.row.Reused == nil {
				t.row.TLS = elapsed(t.tls)
			}
			t.mu.Unlock()
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				t.mu.Lock()
				t.wrote = time.Now()
				t.mu.Unlock()
			}
		},
		GotFirstResponseByte: func() {
			t.mu.Lock()
			t.row.TTFB = elapsed(t.wrote)
			t.mu.Unlock()
		},
	}
}

func (t *attemptTrace) finish(ctx context.Context, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.finished {
		return
	}
	t.finished = true
	t.row.Read = elapsed(t.headers)
	var timeout interface{ Timeout() bool }
	switch {
	case err == io.EOF:
		t.row.State = "eof"
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout():
		t.row.State = "timeout"
	case errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled):
		t.row.State = "canceled"
	case err != nil:
		t.row.State = "error"
	default:
		t.row.State = "closed"
	}
}

func observedRoundTrip(base http.RoundTripper, req *http.Request, c *observation.Capture) (*http.Response, error) {
	ctx := req.Context()
	m := metrics.From(ctx)
	if m == nil || c == nil {
		return base.RoundTrip(req)
	}
	t := &attemptTrace{row: metrics.HTTPAttempt{State: "pending"}}
	m.ObserveHTTP(c.Stage, c.Attempt, func() metrics.HTTPAttempt { row := t.snapshot(); row.LogicalCallNo = c.LogicalCallNo; return row })
	resp, err := base.RoundTrip(req.WithContext(httptrace.WithClientTrace(ctx, t.hooks())))
	if err != nil || resp == nil || resp.Body == nil {
		t.finish(ctx, err)
		return resp, err
	}
	t.mu.Lock()
	t.headers = time.Now()
	t.row.Status, t.row.State = resp.StatusCode, "headers"
	t.mu.Unlock()
	resp.Body = &tracedBody{ReadCloser: resp.Body, ctx: ctx, trace: t}
	return resp, err
}

type tracedBody struct {
	io.ReadCloser
	ctx   context.Context
	trace *attemptTrace
}

func (b *tracedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.trace.finish(b.ctx, err)
	}
	return n, err
}

func (b *tracedBody) Close() error {
	err := b.ReadCloser.Close()
	b.trace.finish(b.ctx, err)
	return err
}

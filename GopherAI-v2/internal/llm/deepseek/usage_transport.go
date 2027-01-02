package deepseek

import (
	"GopherAI/internal/llm/observation"
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync"
)

// Response observation is passive. No prefetch, goroutine, disk or body logging.
type usageTransport struct{ base http.RoundTripper }
type sdkTransport struct{ base http.RoundTripper }

func (t sdkTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	observation.Current(req.Context()).Additive()
	return t.base.RoundTrip(req)
}

type countsTransport struct{ base http.RoundTripper }

func (t countsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return usageTransport{t.base}.observe(req, true)
}

func (t usageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.observe(req, false)
}
func (t usageTransport) observe(req *http.Request, only bool) (*http.Response, error) {
	c := observation.Current(req.Context())
	c.Additive()
	resp, err := observedRoundTrip(t.base, req, c)
	if err == nil && resp != nil && resp.StatusCode == http.StatusOK && resp.Body != nil && c != nil {
		resp.Body = &usageBody{countsOnly: only, ReadCloser: resp.Body, c: c, sse: strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream")}
	}
	return resp, err
}

const maxObservation = 128 << 10

type usageBody struct {
	io.ReadCloser
	mu         sync.Mutex
	c          *observation.Capture
	sse, skip  bool
	countsOnly bool
	buf        []byte
}

func (b *usageBody) add(p []byte) {
	if b.skip {
		return
	}
	if len(p) > maxObservation-len(b.buf) {
		b.c.Incomplete()
		b.skip = true
		b.buf = nil
		return
	}
	b.buf = append(b.buf, p...)
}
func (b *usageBody) flush() {
	line := bytes.TrimSpace(b.buf)
	if b.sse {
		if v, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			line = bytes.TrimSpace(v)
		} else {
			line = nil
		}
	}
	if !b.skip && bytes.Contains(line, []byte(`"usage"`)) {
		b.c.ObserveAdditive(line, !b.countsOnly)
	}
	b.buf = b.buf[:0]
	b.skip = false
}
func (b *usageBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	data := p[:n]
	if b.sse {
		for {
			line, rest, ok := bytes.Cut(data, []byte{'\n'})
			if !ok {
				break
			}
			b.add(line)
			b.flush()
			data = rest
		}
	}
	b.add(data)
	if err == io.EOF {
		b.flush()
	}
	return n, err
}
func (b *usageBody) Close() error { b.mu.Lock(); b.flush(); b.mu.Unlock(); return b.ReadCloser.Close() }

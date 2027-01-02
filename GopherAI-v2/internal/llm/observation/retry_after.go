package observation

import "net/http"

// RetryAfterTransport preserves only the presence of an upstream delay.
// EINO drops the response headers when converting the provider error.
type RetryAfterTransport struct{ Base http.RoundTripper }

func (t RetryAfterTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.Base.RoundTrip(req)
	if resp != nil && resp.StatusCode >= 400 && resp.Header.Get("Retry-After") != "" {
		if c := Current(req.Context()); c != nil {
			c.RetryAfter.Store(true)
		}
	}
	return resp, err
}

package bailian

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"GopherAI/config"
)

const (
	Model        = "qwen3.7-text-embedding-flash"
	Dimension    = 1024
	IndexVersion = "qwen37-embedding-flash-v1"
)

var (
	ErrConfig      = errors.New("invalid embedding configuration")
	ErrInput       = errors.New("invalid embedding input")
	ErrResponse    = errors.New("invalid embedding response")
	ErrUnavailable = errors.New("embedding service unavailable")
	workspaceID    = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9-]{0,62}$")
)

type HTTPError struct{ Status int }

func (e *HTTPError) Error() string { return fmt.Sprintf("Bailian embedding HTTP %d", e.Status) }

type Client struct {
	queries, documents chan struct{}
	pauseUntil         atomic.Int64
	http               *http.Client
	endpoint, key      string
	batch              int
}

func New(r config.RAGConfig) (*Client, error) {
	cfg := r.Embedding
	if cfg.Provider != "bailian" || cfg.Model != Model || cfg.Dimension != Dimension || cfg.BatchSize < 1 || cfg.BatchSize > 20 || r.EmbeddingTimeoutMS < 1 || r.EmbeddingTimeoutMS > 60000 || r.Qdrant.IndexVersion != IndexVersion {
		return nil, ErrConfig
	}
	key := strings.TrimSpace(os.Getenv("DASHSCOPE_API_KEY"))
	ws := strings.TrimSpace(os.Getenv("DASHSCOPE_WORKSPACE_ID"))
	if key == "" || !workspaceID.MatchString(ws) {
		return nil, fmt.Errorf("%w: require DASHSCOPE_API_KEY and DASHSCOPE_WORKSPACE_ID", ErrConfig)
	}
	return &Client{queries: make(chan struct{}, 8), documents: make(chan struct{}, 1),
		http:     &http.Client{Timeout: time.Duration(r.EmbeddingTimeoutMS) * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		endpoint: "https://" + ws + ".cn-beijing.maas.aliyuncs.com/api/v1/services/embeddings/text-embedding/text-embedding",
		key:      key, batch: cfg.BatchSize,
	}, nil
}

func transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return ErrUnavailable
}

func (c *Client) Paused() bool { return time.Now().UnixNano() < c.pauseUntil.Load() }

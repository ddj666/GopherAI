package bailian

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

type response struct {
	Code   string `json:"code"`
	Model  string `json:"model"`
	Output struct {
		Embeddings []struct {
			Index     *int       `json:"index"`
			TextIndex *int       `json:"text_index"`
			Vector    []*float32 `json:"embedding"`
		} `json:"embeddings"`
	} `json:"output"`
	Usage struct {
		Total *int64 `json:"total_tokens"`
	} `json:"usage"`
}

func (c *Client) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	return c.embed(ctx, "document", texts)
}

func (c *Client) EmbedQuery(ctx context.Context, query string) ([]float32, error) {
	vectors, err := c.embed(ctx, "query", []string{query})
	if err != nil {
		return nil, err
	}
	return vectors[0], nil
}

func (c *Client) embed(ctx context.Context, kind string, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, ErrInput
	}
	for _, s := range texts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.TrimSpace(s) == "" || !utf8.ValidString(s) {
			return nil, ErrInput
		}
	}
	vectors := make([][]float32, 0, len(texts))
	for len(texts) > 0 {
		n := min(len(texts), c.batch)
		batch, err := c.request(ctx, kind, texts[:n])
		if err != nil {
			return nil, err
		}
		vectors = append(vectors, batch...)
		texts = texts[n:]
	}
	return vectors, nil
}

func (c *Client) request(ctx context.Context, kind string, texts []string) ([][]float32, error) {
	slots := c.queries
	if kind == "document" {
		slots = c.documents
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case slots <- struct{}{}:
	}
	defer func() { <-slots }()
	if c.Paused() {
		return nil, &HTTPError{Status: 429}
	}
	body, err := json.Marshal(map[string]any{"model": Model, "input": map[string]any{"texts": texts}, "parameters": map[string]any{"dimension": Dimension, "text_type": kind, "output_type": "dense"}})
	if err != nil {
		return nil, ErrInput
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, ErrConfig
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, transportError(ctx, err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusPaymentRequired {
		c.pauseUntil.Store(time.Now().Add(time.Minute).UnixNano())
	}
	if res.StatusCode != http.StatusOK {
		return nil, &HTTPError{Status: res.StatusCode}
	}
	const maxBody = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, transportError(ctx, err)
	}
	var out response
	if len(raw) > maxBody || json.Unmarshal(raw, &out) != nil || out.Code != "" || out.Model != "" && out.Model != Model || len(out.Output.Embeddings) != len(texts) {
		return nil, ErrResponse
	}
	vectors := make([][]float32, len(texts))
	for _, item := range out.Output.Embeddings {
		idx := item.Index
		if idx == nil {
			idx = item.TextIndex
		}
		if idx == nil || item.TextIndex != nil && *idx != *item.TextIndex || *idx < 0 || *idx >= len(texts) || vectors[*idx] != nil || len(item.Vector) != Dimension {
			return nil, ErrResponse
		}
		vec := make([]float32, Dimension)
		var norm float64
		for j, x := range item.Vector {
			if x == nil {
				return nil, ErrResponse
			}
			vec[j] = *x
			norm += float64(*x) * float64(*x)
		}
		if !(norm > 0 && norm <= math.MaxFloat32) {
			return nil, ErrResponse
		}
		vectors[*idx] = vec
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var tokens any
	if out.Usage.Total != nil {
		tokens = *out.Usage.Total
	}
	slog.InfoContext(ctx, "embedding_usage", "model", Model, "text_type", kind, "count", len(texts), "total_tokens", tokens)
	return vectors, nil
}

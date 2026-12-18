package bailian

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"GopherAI/config"
	"github.com/BurntSushi/toml"
)

func template(t *testing.T) config.RAGConfig {
	t.Helper()
	var cfg config.Config
	if _, err := toml.DecodeFile("../../../config/config.example.toml", &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg.RAG
}

func mock(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	t.Setenv("DASHSCOPE_API_KEY", "mock")
	t.Setenv("DASHSCOPE_WORKSPACE_ID", "test")
	c, err := New(template(t))
	if err != nil {
		t.Fatal(err)
	}
	if c.http.Timeout != 700*time.Millisecond || c.batch != 16 || !strings.HasPrefix(c.endpoint, "https://test.cn-beijing.maas.aliyuncs.com/") {
		t.Fatal("unexpected defaults")
	}
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	c.endpoint = s.URL
	return c
}

func TestBatchAndQuery(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model      string
			Input      struct{ Texts []string }
			Parameters struct {
				Dimension int
				Type      string `json:"text_type"`
				Output    string `json:"output_type"`
			}
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer mock" || body.Model != Model || body.Parameters.Dimension != Dimension || body.Parameters.Output != "dense" {
			t.Error("invalid request")
		}
		n := calls.Add(1)
		texts := body.Input.Texts
		if n == 1 && len(texts) != 16 || n == 2 && len(texts) != 1 || n <= 2 && body.Parameters.Type != "document" || n == 3 && (body.Parameters.Type != "query" || len(texts) != 1) {
			t.Error("wrong batch or type")
		}
		var rows []map[string]any
		for i := len(texts) - 1; i >= 0; i-- {
			v := make([]float32, Dimension)
			v[0] = float32(len(texts[i]))
			rows = append(rows, map[string]any{"index": i, "embedding": v})
		}
		json.NewEncoder(w).Encode(map[string]any{"output": map[string]any{"embeddings": rows}, "usage": map[string]int{"total_tokens": 27}})
	})
	texts := make([]string, 17)
	for i := range texts {
		texts[i] = strings.Repeat("x", i+1)
	}
	v, err := c.EmbedDocuments(context.Background(), texts)
	if err != nil || len(v) != 17 {
		t.Fatal(err)
	}
	for i, row := range v {
		if len(row) != Dimension || row[0] != float32(i+1) {
			t.Fatal(i)
		}
	}
	q, err := c.EmbedQuery(context.Background(), "xyz")
	if err != nil || len(q) != Dimension || q[0] != 3 || calls.Load() != 3 {
		t.Fatal(err)
	}
}

func TestRejectResponse(t *testing.T) {
	vector := "[" + strings.Repeat("0,", 1023) + "1]"
	row := func(index int, v string) string { return fmt.Sprintf(`{"index":%d,"embedding":%s}`, index, v) }
	for _, data := range []string{"", row(1, vector), row(0, "[1]"), row(0, "["+strings.Repeat("0,", 1023)+"0]"), row(0, strings.Replace(vector, "0", "null", 1)), row(0, "[NaN]"), row(0, "[1e999]"), row(0, vector) + "," + row(0, vector)} {
		c := mock(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"output":{"embeddings":[%s]}}`, data) })
		texts := []string{"one"}
		if strings.Count(data, "index") == 2 {
			texts = append(texts, "two")
		}
		if rows, err := c.EmbedDocuments(context.Background(), texts); !errors.Is(err, ErrResponse) || rows != nil {
			t.Fatal("invalid response accepted")
		}
	}
}

func TestFailureAndTimeout(t *testing.T) {
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "private", 429) })
	ctx := context.Background()
	if _, err := c.EmbedQuery(ctx, " "); !errors.Is(err, ErrInput) {
		t.Fatal(err)
	}
	_, err := c.EmbedQuery(ctx, "private")
	var api *HTTPError
	if !errors.As(err, &api) || api.Status != 429 || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	c = mock(t, func(w http.ResponseWriter, r *http.Request) { time.Sleep(80 * time.Millisecond) })
	c.http.Timeout = 10 * time.Millisecond
	if _, err = c.EmbedQuery(ctx, "x"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = c.EmbedQuery(stopped, "x"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestConfig(t *testing.T) {
	cfg := template(t)
	t.Setenv("DASHSCOPE_API_KEY", "")
	if _, err := New(cfg); !errors.Is(err, ErrConfig) {
		t.Fatal(err)
	}
	t.Setenv("DASHSCOPE_API_KEY", "mock")
	t.Setenv("DASHSCOPE_WORKSPACE_ID", "test")
	cfg.Qdrant.IndexVersion = "obsolete"
	if _, err := New(cfg); !errors.Is(err, ErrConfig) {
		t.Fatal(err)
	}
}

func TestLiveEmbedding(t *testing.T) {
	if os.Getenv("GOPHERAI_TEST_BAILIAN") != "1" {
		t.Skip("live API disabled")
	}
	c, err := New(template(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	docs, err := c.EmbedDocuments(ctx, []string{"员工工作满一年可休五天年假。", "打印机缺纸时请补充纸张。"})
	if err != nil {
		t.Fatal(err)
	}
	q, err := c.EmbedQuery(ctx, "上班一年能休几天？")
	if err != nil {
		t.Fatal(err)
	}
	cosine := func(v []float32) float64 {
		var dot, qn, vn float64
		for i, x := range q {
			a, b := float64(x), float64(v[i])
			dot += a * b
			qn += a * a
			vn += b * b
		}
		return dot / math.Sqrt(qn*vn)
	}
	if cosine(docs[0]) <= cosine(docs[1]) {
		t.Fatal("unexpected semantic order")
	}
}

func TestQuotaAndIsolation(t *testing.T) {
	var calls atomic.Int32
	c := mock(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(429) })
	c.documents <- struct{}{}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err := c.EmbedQuery(ctx, "test")
	<-c.documents
	if err == nil || !c.Paused() {
		t.Fatal("quota was ignored")
	}
	_, err = c.EmbedDocuments(ctx, []string{"doc"})
	if err == nil || calls.Load() != 1 {
		t.Fatal("unexpected retry")
	}
}

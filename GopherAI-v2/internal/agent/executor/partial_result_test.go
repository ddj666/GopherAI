package executor

import (
	"GopherAI/config"
	"GopherAI/internal/agent/tool"
	"context"
	"github.com/cloudwego/eino/schema"
	"testing"
	"time"
)

func batchFixture(t *testing.T, ctx context.Context, parallel bool, args ...string) ([]Item, int, error) {
	reg, err := tool.NewRegistry(tool.Entry{Definition: &schema.ToolInfo{Name: "get_weather"}, Prepare: func(s string) (tool.Call, tool.Result) {
		return tool.Call{Input: s, Key: tool.ArgumentsKey{Text: s}, Execute: func(ctx context.Context, _ int) tool.Result {
			switch s {
			case "wait":
				<-ctx.Done()
				return tool.Result{Status: "failed"}
			case "slow":
				return tool.Result{Status: "timeout"}
			}
			return tool.Result{Status: "ok", Data: []string{s}}
		}}, tool.Result{}
	}})
	if err != nil {
		t.Fatal(err)
	}
	e := New(config.AgentConfig{ParallelEnabled: parallel})
	var reqs []Request
	for i, s := range args {
		reqs = append(reqs, Request{Name: "get_weather", ID: string(rune('A' + i)), Arguments: s})
	}
	batch, err := e.Run(ctx, reg, reqs, 1)
	if context.Cause(ctx) == ErrWorkDeadline && !batch.TimedOut {
		t.Fatal("missing timeout")
	}
	return batch.Items, e.Attempts(), err
}
func TestV221P09(t *testing.T) {
	ctx, cancel := context.WithTimeoutCause(t.Context(), 80*time.Millisecond, ErrWorkDeadline)
	defer cancel()
	rows, n, err := batchFixture(t, ctx, true, "杭州", "wait")
	if err != nil || n != 2 || len(rows) != 2 || rows[0].Result.Status != "ok" || rows[1].Result.Status != "timeout" {
		t.Fatalf("lost successful item: n=%d rows=%d err=%v", n, len(rows), err)
	}
}

func TestV221P07(t *testing.T) {
	rows, n, err := batchFixture(t, t.Context(), true, "杭州", "上海", "南京")
	if err != nil || n != 3 {
		t.Fatal(err)
	}
	for i, s := range []string{"杭州", "上海", "南京"} {
		if rows[i].Result.Data[0] != s {
			t.Fatal(rows)
		}
	}
}
func TestV221P08(t *testing.T) {
	rows, n, err := batchFixture(t, t.Context(), true, "杭州", "slow", "南京")
	if err != nil || n != 3 || rows[0].Result.Status != "ok" || rows[1].Result.Status != "timeout" || rows[2].Result.Status != "ok" {
		t.Fatal(rows, err)
	}
}
func TestV221P10(t *testing.T) {
	ctx, cancel := context.WithTimeoutCause(t.Context(), 70*time.Millisecond, ErrWorkDeadline)
	defer cancel()
	reg, err := tool.NewRegistry(tool.Entry{Definition: &schema.ToolInfo{Name: "get_weather"}, Prepare: func(s string) (tool.Call, tool.Result) {
		return tool.Call{Key: tool.ArgumentsKey{Text: s}, Execute: func(c context.Context, _ int) tool.Result { <-c.Done(); return tool.Result{} }}, tool.Result{}
	}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.AgentConfig{ParallelEnabled: true}
	cfg.Executor.RequestConcurrency = 1
	e := New(cfg)
	batch, err := e.Run(ctx, reg, []Request{{ID: "1", Name: "get_weather", Arguments: "杭州"}, {ID: "2", Name: "get_weather", Arguments: "南京"}}, 1)
	if err != nil || !batch.TimedOut || e.Attempts() != 1 || batch.Items[1].Result.Attempts != 0 || batch.Items[1].Result.Status != "not_started" {
		t.Fatal(batch, e.Attempts(), err)
	}
}
func TestV221P11(t *testing.T) {
	ctx, cancel := context.WithTimeoutCause(t.Context(), 70*time.Millisecond, ErrWorkDeadline)
	defer cancel()
	merges := 0
	reg, _ := tool.NewRegistry(tool.Entry{Definition: &schema.ToolInfo{Name: "search_document"}, Prepare: func(s string) (tool.Call, tool.Result) {
		return tool.Call{Key: tool.ArgumentsKey{Text: s}, Execute: func(c context.Context, _ int) tool.Result {
			if s == "wait" {
				<-c.Done()
				return tool.Result{}
			}
			return tool.Result{Status: "ok", Merge: &tool.Deferred{Apply: func(r *tool.Result) { merges++; r.SourceRef = "D1" }}}
		}}, tool.Result{}
	}})
	e := New(config.AgentConfig{})
	reqs := []Request{{Name: "search_document", ID: "a"}, {Name: "search_document", ID: "b", Arguments: "wait"}, {Name: "search_document", ID: "c"}}
	batch, err := e.Run(ctx, reg, reqs, 1)
	if err != nil || !batch.TimedOut || merges != 1 || e.Attempts() != 2 {
		t.Fatal(err, merges)
	}
	for i, r := range batch.Items {
		if r.Result.CallID != reqs[i].ID || i != 1 && r.Result.SourceRef != "D1" {
			t.Fatal(r)
		}
	}
	cached, err := e.Run(t.Context(), reg, reqs[:1], 2)
	if err != nil || !cached.Items[0].Cached || merges != 1 || e.Attempts() != 2 {
		t.Fatal("cache miss")
	}
}
func TestV221P12(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	reg, _ := tool.NewRegistry(tool.Entry{Definition: &schema.ToolInfo{Name: "stop"}, Prepare: func(string) (tool.Call, tool.Result) {
		return tool.Call{Execute: func(c context.Context, _ int) tool.Result { close(started); <-c.Done(); return tool.Result{} }}, tool.Result{}
	}})
	go func() {
		select {
		case <-started:
			cancel()
		case <-ctx.Done():
		}
	}()
	batch, err := New(config.AgentConfig{}).Run(ctx, reg, []Request{{Name: "stop"}}, 1)
	if err != context.Canceled || batch.TimedOut || batch.Items != nil {
		t.Fatal(err)
	}
	ctx2, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer stop()
	if _, _, err = batchFixture(t, ctx2, true, "杭州"); err != context.DeadlineExceeded {
		t.Fatal("request timeout recovered")
	}
}

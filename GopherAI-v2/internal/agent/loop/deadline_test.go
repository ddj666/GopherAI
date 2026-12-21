package loop

import (
	"GopherAI/config"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/llm"
	"context"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

type decisionProbe struct {
	model.ToolCallingChatModel
	fn func(context.Context) (*schema.Message, error)
}

func (m decisionProbe) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	return m.fn(ctx)
}
func TestV221P13(t *testing.T) {
	workEnd := time.Now().Add(100 * time.Millisecond)
	ctx, cancel := context.WithDeadline(t.Context(), workEnd.Add(20*time.Second))
	defer cancel()
	called := false
	m := decisionProbe{fn: func(c context.Context) (*schema.Message, error) {
		called = true
		if end, _ := c.Deadline(); !end.Equal(workEnd) {
			t.Fatalf("decision deadline %v want %v", end, workEnd)
		}
		<-c.Done()
		return nil, c.Err()
	}}
	out, err := Run(ctx, m, Request{}, Events{})
	if !called || err != nil || len(out.Messages) == 0 || ctx.Err() != nil {
		t.Fatalf("no reserve: %v", err)
	}
}

func providerFor(t *testing.T, m decisionProbe) model.ToolCallingChatModel {
	old := config.AgentSettings()
	t.Chdir(t.TempDir())
	if err := os.Mkdir("config", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("config/config.toml", []byte("[agent.model]\nmaxConcurrency=1\nretryEnabled=true\nretryBaseDelayMs=1000"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.InitConfig(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { config.GetConfig().Agent = old })
	p := llm.NewManagedProvider(llm.ProviderFunc(func(context.Context) (model.ToolCallingChatModel, error) { return m, nil }), budget.Admit)
	managed, err := p.NewChatModel(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return managed
}
func TestV221P14(t *testing.T) {
	started, release, done := make(chan struct{}, 1), make(chan struct{}), make(chan struct{})
	m := providerFor(t, decisionProbe{fn: func(ctx context.Context) (*schema.Message, error) {
		started <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return schema.AssistantMessage("ok", nil), nil
	}})
	go func() { defer close(done); _, _ = m.Generate(t.Context(), nil) }()
	<-started
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second+60*time.Millisecond)
	defer cancel()
	out, err := Run(ctx, m, Request{}, Events{})
	close(release)
	<-done
	if err != nil || len(started) != 0 || !strings.Contains(out.Messages[0].Content, "已超时") {
		t.Fatal("queue did not respect reserve", err)
	}
	check, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	if _, err = m.Generate(check, nil); err != nil {
		t.Fatal("leaked permit", err)
	}
}
func TestV221P15(t *testing.T) {
	n := 0
	m := providerFor(t, decisionProbe{fn: func(context.Context) (*schema.Message, error) {
		n++
		return nil, &net.OpError{Op: "dial", Err: net.ErrClosed}
	}})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second+300*time.Millisecond)
	defer cancel()
	out, err := Run(ctx, m, Request{}, Events{})
	if n != 1 || err != nil || !strings.Contains(out.Messages[0].Content, "已超时") {
		t.Fatal("retry crossed deadline", n, err)
	}
}
func TestV221P16(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	out, err := Run(ctx, nil, Request{FirstTool: func(context.Context) string { t.Fatal("tool selection"); return "" }}, Events{})
	if err != nil || !strings.Contains(out.Messages[0].Content, "已超时") {
		t.Fatal(err)
	}
}
func TestV221P17(t *testing.T) {
	reg, _ := tool.NewRegistry(tool.Entry{Definition: &schema.ToolInfo{Name: "probe"}, Prepare: func(string) (tool.Call, tool.Result) {
		return tool.Call{Execute: func(context.Context, int) tool.Result {
			return tool.Result{Status: "ok", Data: []string{"retained_fact"}}
		}}, tool.Result{}
	}})
	n := 0
	m := decisionProbe{fn: func(c context.Context) (*schema.Message, error) {
		n++
		if n == 1 {
			return schema.AssistantMessage("", []schema.ToolCall{{ID: "one", Function: schema.FunctionCall{Name: "probe", Arguments: "{}"}}}), nil
		}
		<-c.Done()
		return nil, c.Err()
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second+100*time.Millisecond)
	defer cancel()
	out, err := Run(ctx, m, Request{Registry: reg}, Events{})
	if err != nil || n != 2 || len(out.Messages) != 3 || out.Messages[2].ToolCallID != "one" || !strings.Contains(out.Messages[2].Content, "retained_fact") {
		t.Fatal(n, err, out)
	}
}

func TestWorkDeadlineAfterCallsAccepted(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second+80*time.Millisecond)
	defer cancel()
	var work context.Context
	m := decisionProbe{fn: func(c context.Context) (*schema.Message, error) {
		work = c
		return schema.AssistantMessage("", []schema.ToolCall{{ID: "a", Function: schema.FunctionCall{Name: "probe", Arguments: "a"}}, {ID: "b", Function: schema.FunctionCall{Name: "probe", Arguments: "b"}}}), nil
	}}
	reg, _ := tool.NewRegistry(tool.Entry{Definition: &schema.ToolInfo{Name: "probe"}, Prepare: func(s string) (tool.Call, tool.Result) {
		<-work.Done()
		return tool.Call{Key: tool.ArgumentsKey{Text: s}, Execute: func(context.Context, int) tool.Result { t.Fatal("late dispatch"); return tool.Result{} }}, tool.Result{}
	}})
	out, err := Run(ctx, m, Request{Registry: reg}, Events{})
	if err != nil || len(out.Messages) != 4 || out.Messages[2].ToolCallID != "a" || out.Messages[3].ToolCallID != "b" || !strings.Contains(out.Messages[2].Content, "not_started") {
		t.Fatal(err, out)
	}
}

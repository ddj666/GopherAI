package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type stub struct {
	model.ToolCallingChatModel
	gen    func(context.Context) (*schema.Message, error)
	stream func(context.Context) (*schema.StreamReader[*schema.Message], error)
}

func (s stub) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	return s.gen(ctx)
}
func (s stub) Stream(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return s.stream(ctx)
}

func TestManagedWire(t *testing.T) {
	type request struct {
		Stream bool
		Tools  []struct{ Function struct{ Name string } }
		Choice any `json:"tool_choice"`
		Max    int `json:"max_tokens"`
	}
	seen := make(chan request, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var x request
		if err := json.NewDecoder(r.Body).Decode(&x); err != nil {
			t.Error(err)
		}
		seen <- x
		if x.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		} else {
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		}
	}))
	defer server.Close()
	ctx := t.Context()
	raw, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{BaseURL: server.URL, Model: "fixture", APIKey: "local"})
	if err != nil {
		t.Fatal(err)
	}
	root := Manage(raw, budget.Admit)
	defs := []*schema.ToolInfo{{Name: "first"}, {Name: "second"}}
	full, err := root.WithTools(defs)
	if err != nil {
		t.Fatal(err)
	}
	single, err := full.WithTools(defs[:1])
	if err != nil {
		t.Fatal(err)
	}
	if _, err = single.WithTools(nil); err == nil {
		t.Fatal("failed binding accepted")
	}
	for _, tc := range []struct {
		m    model.ToolCallingChatModel
		name string
		o    []model.Option
	}{
		{root, "", nil}, {full, "firstsecond", nil}, {single, "first", []model.Option{model.WithToolChoice(schema.ToolChoiceForced)}},
		{full, "second", []model.Option{model.WithTools(defs[1:])}}, {full, "", []model.Option{model.WithTools([]*schema.ToolInfo{})}}, {full, "firstsecond", nil},
	} {
		if _, ok := tc.m.(*ManagedChatModel); !ok {
			t.Fatal("unmanaged")
		}
		for _, stream := range []bool{false, true} {
			opts := append(tc.o, model.WithMaxTokens(77))
			msgs := []*schema.Message{schema.UserMessage("sample")}
			if stream {
				sr, e := tc.m.Stream(ctx, msgs, opts...)
				if e != nil {
					t.Fatal(e)
				}
				for {
					_, e = sr.Recv()
					if e == io.EOF {
						break
					}
					if e != nil {
						t.Fatal(e)
					}
				}
				sr.Close()
			} else if _, e := tc.m.Generate(ctx, msgs, opts...); e != nil {
				t.Fatal(e)
			}
			x := <-seen
			var got string
			for _, d := range x.Tools {
				got += d.Function.Name
			}
			if got != tc.name || x.Max != 77 || x.Stream != stream || tc.name == "first" && !strings.Contains(fmt.Sprint(x.Choice), "first") {
				t.Fatalf("wire %+v", x)
			}
		}
	}
}

func TestManagedCancelBeforeSubmit(t *testing.T) {
	ctx, cancel := context.WithCancel(budget.Start(t.Context(), "old", ""))
	room := budget.Room(ctx, metrics.FinalAnswer)
	var undone atomic.Int32
	hold := func(c context.Context, s metrics.ModelStage, q []*schema.Message, defs []*schema.ToolInfo, o []model.Option) ([]model.Option, func(*metrics.Usage), func(), error) {
		opts, finish, undo, e := budget.Admit(c, s, q, defs, o)
		if e == nil {
			cancel()
		}
		return opts, finish, func() { undo(); undone.Add(1) }, e
	}
	m := Manage(stub{}, hold)
	if _, e := m.Generate(ctx, nil, model.WithMaxTokens(-1)); !errors.Is(e, errOptions) {
		t.Fatal(e)
	}
	if _, e := m.Generate(ctx, nil, model.WithTools([]*schema.ToolInfo{{Name: "big", Desc: strings.Repeat("长", 33000)}})); !errors.Is(e, budget.ErrLimit) {
		t.Fatal(e)
	}
	if _, e := m.Generate(ctx, nil); !errors.Is(e, context.Canceled) || undone.Load() != 1 || budget.Room(ctx, metrics.FinalAnswer) != room {
		t.Fatal(e)
	}
}

func TestStreamAccounting(t *testing.T) {
	for _, mode := range []string{"blocked-read", "blocked-write", "eof", "error", "missing"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			var finishes atomic.Int32
			var input atomic.Int64
			hold := func(c context.Context, s metrics.ModelStage, q []*schema.Message, defs []*schema.ToolInfo, o []model.Option) ([]model.Option, func(*metrics.Usage), func(), error) {
				opts, finish, undo, e := budget.Admit(c, s, q, defs, o)
				return opts, func(u *metrics.Usage) {
					finishes.Add(1)
					if u != nil {
						input.Store(u.Input)
					}
					finish(u)
				}, undo, e
			}
			sent := make(chan struct{})
			exited := make(chan struct{})
			broken := errors.New("interrupted")
			m := Manage(stub{stream: func(c context.Context) (*schema.StreamReader[*schema.Message], error) {
				sr, w := schema.Pipe[*schema.Message](0)
				go func() {
					defer close(exited)
					defer w.Close()
					w.Send(schema.AssistantMessage("first", nil), nil)
					close(sent)
					if strings.HasPrefix(mode, "blocked") {
						<-c.Done()
						return
					}
					if mode == "error" {
						w.Send(nil, broken)
						return
					}
					w.Send(&schema.Message{ResponseMeta: &schema.ResponseMeta{FinishReason: "stop"}}, nil)
					if mode != "missing" {
						for _, n := range []int{7, 7, 12, 0} {
							w.Send(&schema.Message{ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{PromptTokens: n}}}, nil)
						}
					}
				}()
				return sr, nil
			}}, hold)
			sr, closeStream, e := OpenStream(ctx, m, nil)
			if e != nil {
				t.Fatal(e)
			}
			<-sent
			if mode != "blocked-write" {
				first, e := sr.Recv()
				if e != nil || first.Content != "first" {
					t.Fatal(e)
				}
				if mode != "blocked-read" {
					for {
						_, e = sr.Recv()
						if e != nil {
							break
						}
					}
					if mode == "error" && e != broken || mode != "error" && e != io.EOF || finishes.Load() != 1 {
						t.Fatal(e)
					}
				}
			}
			closeStream()
			closeStream()
			<-exited
			if ctx.Err() != nil || finishes.Load() != 1 || mode == "eof" && input.Load() != 12 || mode != "eof" && input.Load() != 0 {
				t.Fatal(ctx.Err(), finishes.Load(), input.Load())
			}
		})
	}
}

func TestManagedIsolation(t *testing.T) {
	entered := make(chan struct{})
	var submissions atomic.Int32
	p := NewManagedProvider(ProviderFunc(func(context.Context) (model.ToolCallingChatModel, error) {
		return stub{gen: func(ctx context.Context) (*schema.Message, error) {
			if submissions.Add(1) == 1 {
				close(entered)
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return schema.AssistantMessage("ok", nil), nil
		}}, nil
	}), budget.Admit)
	ctx := t.Context()
	m, _ := p.NewChatModel(ctx)
	old, cancel := context.WithCancel(budget.Start(ctx, "old", ""))
	defer cancel()
	done := make(chan error, 1)
	go func() { _, e := Generate(old, metrics.Summary, m, nil); done <- e }()
	<-entered
	next := budget.Start(ctx, "new", "")
	reply, e := Generate(next, metrics.FinalAnswer, m, []*schema.Message{schema.UserMessage("test")})
	if e != nil || reply.Content != "ok" {
		t.Fatal(e)
	}
	room := budget.Room(next, metrics.FinalAnswer)
	cancel()
	if !errors.Is(<-done, context.Canceled) || budget.Room(next, metrics.FinalAnswer) != room || len(p.summary) != 0 || submissions.Load() != 2 {
		t.Fatal("shared state")
	}
}

func TestCacheBounds(t *testing.T) {
	for _, cached := range []int{0, 101, 60} {
		msg := &schema.Message{ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{PromptTokens: 100, PromptTokenDetails: schema.PromptTokenDetails{CachedTokens: cached}}}}
		if ModelUsage(msg).CacheKnown != (cached == 60) {
			t.Fatal(cached)
		}
	}
	if ModelUsage(&schema.Message{}) != nil {
		t.Fatal("missing usage")
	}
}

func TestConcurrentToolIsolation(t *testing.T) {
	first := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	raw := stub{gen: func(c context.Context) (*schema.Message, error) {
		if c.Value(accountKey{}) == "A" {
			close(first)
			<-c.Done()
			return nil, c.Err()
		}
		return schema.AssistantMessage("other", nil), nil
	}}
	gate := Manage(raw, budget.Admit)
	done := make(chan error, 1)
	run := func(c context.Context, id string) error {
		c = budget.Start(context.WithValue(c, accountKey{}, id), id, "")
		msg := schema.UserMessage("shared")
		msg.MultiContent = []schema.ChatMessagePart{{Type: schema.ChatMessagePartTypeImageURL, ImageURL: &schema.ChatMessageImageURL{URL: id}}}
		_, err := gate.Generate(c, []*schema.Message{msg}, model.WithTools([]*schema.ToolInfo{{Name: id}}))
		return err
	}
	go func() { done <- run(ctx, "A") }()
	<-first
	if err := run(t.Context(), "B"); err != nil {
		t.Fatal(err)
	}
	cancel()
	if !errors.Is(<-done, context.Canceled) {
		t.Fatal("late response")
	}
}

type accountKey struct{}

func TestCloseCancelAndEOF(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var settled atomic.Int32
	hold := func(c context.Context, s metrics.ModelStage, q []*schema.Message, d []*schema.ToolInfo, o []model.Option) ([]model.Option, func(*metrics.Usage), func(), error) {
		opts, finish, undo, e := budget.Admit(c, s, q, d, o)
		return opts, func(u *metrics.Usage) { settled.Add(1); finish(u) }, undo, e
	}
	upstream, writer := schema.Pipe[*schema.Message](0)
	m := Manage(stub{stream: func(context.Context) (*schema.StreamReader[*schema.Message], error) { return upstream, nil }}, hold)
	_, closeStream, err := OpenStream(ctx, m, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, fn := range []func(){cancel, writer.Close, closeStream, closeStream} {
		wg.Add(1)
		go func() { defer wg.Done(); fn() }()
	}
	wg.Wait()
	if settled.Load() != 1 {
		t.Fatal(settled.Load())
	}
}

func TestCanceledBeforeStreamPump(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	up, w := schema.Pipe[*schema.Message](0)
	defer w.Close()
	m := Manage(stub{stream: func(context.Context) (*schema.StreamReader[*schema.Message], error) {
		cancel()
		return up, nil
	}}, budget.Admit)
	m.global = make(chan struct{}, 1)
	if _, err := m.Stream(ctx, nil); !errors.Is(err, context.Canceled) || len(m.global) != 0 {
		t.Fatalf("stream err=%v slots=%d", err, len(m.global))
	}
}

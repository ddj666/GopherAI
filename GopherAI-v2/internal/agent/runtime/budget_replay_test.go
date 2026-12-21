package runtime

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/memory"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/llm"
	doc "GopherAI/internal/tools/document"
	img "GopherAI/internal/tools/image"
	weather "GopherAI/internal/tools/weather"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"strings"
	"testing"
)

type replay struct {
	model.ToolCallingChatModel
	t     *testing.T
	name  string
	calls *int
	tools []string
}

func (r replay) WithTools(defs []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	r.tools = nil
	for _, d := range defs {
		r.tools = append(r.tools, d.Name)
	}
	return r, nil
}
func (r replay) capture(method string, m []*schema.Message, opts []model.Option) *schema.Message {
	*r.calls++
	o := model.GetCommonOptions(&model.Options{}, opts...)
	choice := "default"
	if o.ToolChoice != nil {
		choice = string(*o.ToolChoice)
	}
	var roles []string
	for _, msg := range m {
		roles = append(roles, string(msg.Role))
	}
	raw, _ := json.Marshal(m)
	if o.MaxTokens == nil {
		r.t.Fatal("missing output cap")
	}
	r.t.Logf("WIRE %s %d %s %s %x %s %s %d", r.name, *r.calls, method, strings.Join(roles, ","), sha256.Sum256(raw), fmt.Sprint(r.tools), choice, *o.MaxTokens)
	reply := stoppedReply("ready")
	switch {
	case r.name == "summary":
		reply = stoppedReply(`{"summary":"ready","memories":[]}`)
	case r.name == "subset" && *r.calls == 1:
		reply = schema.AssistantMessage("", []schema.ToolCall{{ID: "a", Type: "function", Function: schema.FunctionCall{Name: "search_document", Arguments: `{"query":"地点"}`}}})
		reply.ResponseMeta = &schema.ResponseMeta{FinishReason: "tool_calls"}
	case r.name == "empty" && method == "Stream":
		reply = stoppedReply("")
	}
	reply.ResponseMeta.Usage = &schema.TokenUsage{PromptTokens: 100, CompletionTokens: 5}
	return reply
}
func (r replay) Generate(_ context.Context, m []*schema.Message, o ...model.Option) (*schema.Message, error) {
	return r.capture("Generate", m, o), nil
}
func (r replay) Stream(_ context.Context, m []*schema.Message, o ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return schema.StreamReaderFromArray([]*schema.Message{r.capture("Stream", m, o)}), nil
}

func TestBudgetReplay(t *testing.T) {
	for _, tc := range []struct {
		name string
		n    int
	}{
		{"fast", 1}, {"reuse", 1}, {"forced", 2}, {"subset", 3}, {"normal", 2}, {"stream", 2}, {"empty", 3}, {"image", 1}, {"summary", 1}, {"longCode", 2}, {"longDoc", 2}, {"reject", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := tc.name
			count := 0
			r := replay{t: t, name: name, calls: &count}
			q := "hello"
			switch name {
			case "fast":
				q = "什么是缓存"
			case "longCode":
				q = "完整代码"
			case "longDoc":
				q = "完整文档"
			case "reject":
				q = strings.Repeat("文", 32000)
			}
			ctx := budget.Start(t.Context(), name, q)
			var err error
			switch name {
			case "summary":
				_, err = memory.NewSummarizer(llm.ProviderFunc(func(context.Context) (model.ToolCallingChatModel, error) { return r, nil }))(ctx, "", []*schema.Message{schema.UserMessage("hello")}, nil)
			case "image":
				_, err = img.Describe(ctx, r, "data:image/png;base64,AA==")
			default:
				runner := New(r, func(_ RunRequest, _ *citation.Registry) (Tools, error) {
					exhausted := false
					d := doc.New(func(context.Context, doc.Query) tool.Result { exhausted = true; return tool.Result{Status: "ok"} })
					d.Exhausted = func() bool { return exhausted }
					reg, e := tool.NewRegistry(d, weather.New("", nil, nil, nil))
					return Tools{Registry: reg, FirstTool: func(context.Context) string {
						if name == "forced" {
							return "search_document"
						}
						return ""
					}}, e
				})
				var result RunResult
				result, err = runner.Run(ctx, RunRequest{Question: q, Messages: []*schema.Message{schema.UserMessage(q)}, Stream: name == "fast" || name == "stream" || name == "empty", AllowDirectReuse: name == "fast" || name == "reuse"}, EventSink{Delta: func(string) error { return nil }})
				if name == "reject" {
					if !errors.Is(err, budget.ErrLimit) {
						t.Fatal(err)
					}
					err = nil
				} else if result.Content != "ready" || len(result.Citations) != 0 {
					t.Fatal(result.Content, err)
				}
			}
			if err != nil || count != tc.n {
				t.Fatal(count, err)
			}
		})
	}
}

func TestEmptyStreamBudgetError(t *testing.T) {
	ctx := budget.Start(t.Context(), "fallback", "")
	for i := 0; i < 3; i++ {
		_, done, _, err := budget.Hold(ctx, metrics.FinalAnswer, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		done(&metrics.Usage{Input: 10, Output: 2833})
	}
	n := 0
	tokens := 0
	_, _, err := generateModelReply(ctx, "", "", replay{name: "empty", t: t, calls: &n}, citation.New(nil), &tokens, []*schema.Message{schema.UserMessage("hi")}, "", func(string) error { return nil })
	if !errors.Is(err, budget.ErrLimit) || n != 1 {
		t.Fatal(n, err)
	}
}

type interruptedStream struct {
	model.ToolCallingChatModel
	calls int
	text  string
}

var errBroken = errors.New("fixture disconnect")

func (s *interruptedStream) Stream(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	s.calls++
	r, w := schema.Pipe[*schema.Message](2)
	w.Send(schema.AssistantMessage(s.text, nil), nil)
	w.Send(nil, errBroken)
	w.Close()
	return r, nil
}
func TestGatewayDisconnect(t *testing.T) {
	for _, mode := range []string{"partial", "citation", "weather", "writer"} {
		m := &interruptedStream{text: "hello"}
		refs := citation.New(nil)
		var steps []chat.ToolStep
		if mode == "weather" {
			steps = []chat.ToolStep{{Name: "get_weather", Status: "ok", Input: "杭州", Output: hangzhou}}
		}
		if mode == "citation" {
			m.text = "[D"
		}
		var sent strings.Builder
		_, _, err := generateFinalReply(t.Context(), "fixture", m, refs, new(int), nil, "", func(s string) error {
			if mode == "writer" {
				return errBroken
			}
			sent.WriteString(s)
			return nil
		}, steps)
		if !errors.Is(err, errBroken) || m.calls != 1 {
			t.Fatal(mode, err, m.calls)
		}
		if mode == "weather" && strings.Count(sent.String(), "杭州") != 1 || mode == "citation" && sent.Len() != 0 || mode == "partial" && sent.String() != "hello" {
			t.Fatal(mode, sent.String())
		}
	}
}

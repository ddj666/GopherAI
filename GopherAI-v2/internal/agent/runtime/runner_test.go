package runtime

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/data/rag"
	documenttool "GopherAI/internal/tools/document"
	weathertool "GopherAI/internal/tools/weather"
	"GopherAI/model"
	"context"
	"slices"
	"strings"
	"testing"

	eino "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type scriptedChat struct {
	eino.ToolCallingChatModel
	replies []*schema.Message
	calls   int
	tools   []string
}

func (s *scriptedChat) WithTools(tools []*schema.ToolInfo) (eino.ToolCallingChatModel, error) {
	for _, tool := range tools {
		s.tools = append(s.tools, tool.Name)
	}
	return s, nil
}

func (s *scriptedChat) Generate(_ context.Context, _ []*schema.Message, _ ...eino.Option) (*schema.Message, error) {
	reply := s.replies[s.calls]
	s.calls++
	return reply, nil
}

func stoppedReply(text string) *schema.Message {
	msg := schema.AssistantMessage(text, nil)
	msg.ResponseMeta = &schema.ResponseMeta{FinishReason: "stop"}
	return msg
}

type documentFixture []model.Document

func (f documentFixture) PinnedMetadata(context.Context, int64, []uint) ([]model.Document, error) {
	return f, nil
}

func (documentFixture) LoadSections(context.Context, int64, []uint) ([]rag.Snapshot, error) {
	panic("unexpected section read")
}

func (documentFixture) LoadShortContent(context.Context, int64, uint) (string, error) {
	panic("unexpected content read")
}

func runFixture(ctx context.Context, llm *scriptedChat, req RunRequest, documents documentFixture, events EventSink) (RunResult, error) {
	runner := New(llm, func(req RunRequest, refs *citation.Registry) (Tools, error) {
		search := documenttool.NewSearch(documents, refs.Add, 0, false, req.Scope.DocumentIDs)
		registry, err := tool.NewRegistry(documenttool.New(search.Execute), weathertool.New(req.Scope.RequestID, nil, nil, nil))
		return Tools{Registry: registry, FirstTool: func(ctx context.Context) string {
			if search.Prefer(ctx, req.Question) {
				return documenttool.Name
			}
			return ""
		}}, err
	})
	return runner.Run(ctx, req, events)
}

func TestAutoReplyReusesCompleteDirectAnswer(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first *schema.Message
		reuse bool
		want  string
		calls int
	}{
		{"ordinary", stoppedReply("ready"), true, "ready", 1},
		{"unverified citation", stoppedReply("ready [D1]"), true, "final", 2},
		{"document context", stoppedReply("ready"), false, "final", 2},
		{"truncated", &schema.Message{Content: "partial", ResponseMeta: &schema.ResponseMeta{FinishReason: "length"}}, true, "final", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			llm := &scriptedChat{replies: []*schema.Message{tc.first, stoppedReply("final")}}
			reply, err := runFixture(t.Context(), llm, RunRequest{
				Scope: RunScope{RequestID: "direct"}, Question: "hello",
				Messages: []*schema.Message{schema.UserMessage("hello")}, AllowDirectReuse: tc.reuse,
			}, nil, EventSink{})
			if err != nil || reply.Content != tc.want || llm.calls != tc.calls {
				t.Fatalf("reply=%q calls=%d err=%v", reply.Content, llm.calls, err)
			}
		})
	}
}

func TestAutoReplyStopsIdenticalConsecutiveToolRounds(t *testing.T) {
	call := func(id string, query string) *schema.Message {
		return schema.AssistantMessage("", []schema.ToolCall{{
			ID: id, Type: "function", Function: schema.FunctionCall{
				Name: "search_document", Arguments: "{\"query\":\"" + query + "\"}",
			},
		}})
	}
	llm := &scriptedChat{replies: []*schema.Message{call("one", "AB   CD"), call("two", " ab cd "), stoppedReply("no document")}}
	steps := 0
	reply, err := runFixture(t.Context(), llm, RunRequest{
		Scope: RunScope{RequestID: "repeat"}, Question: "find something",
		Messages: []*schema.Message{schema.UserMessage("find something")}, AllowDirectReuse: true,
	}, nil, EventSink{Step: func(_ model.ToolStep) error { steps++; return nil }})
	if err != nil || !strings.Contains(reply.Content, "no document") || llm.calls != 3 || steps != 1 {
		t.Fatalf("reply=%q calls=%d steps=%d err=%v", reply.Content, llm.calls, steps, err)
	}
}

func TestNamedDocumentLimitsFirstDecisionToDocumentSearch(t *testing.T) {
	llm := &scriptedChat{replies: []*schema.Message{stoppedReply("decision"), stoppedReply("final")}}
	const question = "按照活动安排，几点开始？"
	_, err := runFixture(t.Context(), llm, RunRequest{
		Scope:    RunScope{RequestID: "document-first", DocumentIDs: []uint{7}},
		Question: question, Messages: []*schema.Message{schema.UserMessage(question)}, AllowDirectReuse: true,
	}, documentFixture{{ID: 7, FileName: "活动安排.md"}}, EventSink{})
	if err != nil || !slices.Equal(llm.tools, []string{"search_document", "get_weather", "search_document"}) || llm.calls != 2 {
		t.Fatalf("first tools=%v calls=%d err=%v", llm.tools, llm.calls, err)
	}
}

func TestDocumentExhaustionKeepsWeatherAvailable(t *testing.T) {
	calls := []schema.ToolCall{
		{ID: "a", Type: "function", Function: schema.FunctionCall{Name: "search_document", Arguments: `{"query":"地点"}`}},
		{ID: "b", Type: "function", Function: schema.FunctionCall{Name: "search_document", Arguments: `{"query":"城市"}`}},
	}
	llm := &scriptedChat{replies: []*schema.Message{schema.AssistantMessage("", calls), stoppedReply("结束"), stoppedReply("杭州")}}
	count := 0
	runner := New(llm, func(_ RunRequest, _ *citation.Registry) (Tools, error) {
		doc := documenttool.New(func(context.Context, documenttool.Query) tool.Result { count++; return tool.Result{Status: "ok"} })
		doc.Exhausted = func() bool { return count > 0 }
		reg, err := tool.NewRegistry(doc, weathertool.New("", nil, nil, nil))
		return Tools{Registry: reg}, err
	})
	result, err := runner.Run(t.Context(), RunRequest{Messages: []*schema.Message{schema.UserMessage("查资料")}}, EventSink{})
	if err != nil || count != 1 || len(result.Steps) != 1 || !slices.Equal(llm.tools, []string{"search_document", "get_weather", "get_weather"}) {
		t.Fatalf("executions=%d steps=%v tools=%v err=%v", count, result.Steps, llm.tools, err)
	}
}

func (s *scriptedChat) Stream(_ context.Context, input []*schema.Message, _ ...eino.Option) (*schema.StreamReader[*schema.Message], error) {
	for _, m := range input {
		if strings.Contains(m.Content, "<DEFER_LONG_ANSWER>") {
			panic("decision instruction reached final generation")
		}
	}
	s.calls++
	return schema.StreamReaderFromArray([]*schema.Message{schema.AssistantMessage("完整", nil), stoppedReply("回答")}), nil
}

func TestStreamOnlyEmitsConfirmedAnswer(t *testing.T) {
	req := RunRequest{Question: "hello", Messages: []*schema.Message{schema.UserMessage("hello")}, Stream: true, AllowDirectReuse: true}
	for _, tc := range []struct {
		first string
		want  string
		calls int
	}{
		{"短答", "短答", 1}, {"<DEFER_LONG_ANSWER>", "完整回答", 2}, {strings.Repeat("长", 121), "完整回答", 2}, {"引用[D1]", "完整回答", 2},
	} {
		llm := &scriptedChat{replies: []*schema.Message{stoppedReply(tc.first)}}
		var chunks []string
		reply, err := runFixture(t.Context(), llm, req, nil, EventSink{Delta: func(text string) error { chunks = append(chunks, text); return nil }})
		if err != nil || reply.Content != tc.want || strings.Join(chunks, "") != tc.want || llm.calls != tc.calls || len(chunks) != tc.calls {
			t.Fatalf("reply=%q chunks=%q calls=%d err=%v", reply.Content, chunks, llm.calls, err)
		}
	}
	llm := &scriptedChat{replies: []*schema.Message{stoppedReply("结束")}}
	reply, err := runFixture(t.Context(), llm, req, nil, EventSink{Delta: func(string) error { return context.Canceled }})
	if err != context.Canceled || reply.Content != "" {
		t.Fatalf("content=%s err=%v", reply.Content, err)
	}
}

func TestSelectedDocumentSuffix(t *testing.T) {
	docs := documentFixture{{ID: 7, FileName: "杭州交通指南.md"}}
	for _, tc := range []struct {
		selected bool
		question string
		want     bool
	}{
		{true, "只根据交通指南回答活动费用。", true},
		{true, "根据报名说明回答活动费用。", false},
		{false, "只根据交通指南回答活动费用。", false},
	} {
		search := documenttool.NewSearch(docs, nil, 1, tc.selected, []uint{7})
		if search.Prefer(t.Context(), tc.question) != tc.want {
			t.Fatalf("selected=%t question=%s", tc.selected, tc.question)
		}
	}
}

func TestRepeatedInvalidCallsStopAfterCorrectionOpportunity(t *testing.T) {
	bad := func(id string) *schema.Message {
		return schema.AssistantMessage("", []schema.ToolCall{{ID: id, Type: "function", Function: schema.FunctionCall{Name: "search_document", Arguments: "{}"}}})
	}
	llm := &scriptedChat{replies: []*schema.Message{bad("a"), bad("b"), stoppedReply("无法确认")}}
	res, err := runFixture(t.Context(), llm, RunRequest{Messages: []*schema.Message{schema.UserMessage("查资料")}}, nil, EventSink{})
	if err != nil || llm.calls != 3 || len(res.Steps) != 1 {
		t.Fatalf("calls=%d steps=%v err=%v", llm.calls, res.Steps, err)
	}
}

func TestRepeatedSubsetOfFailedQueriesStops(t *testing.T) {
	call := func(id, q string) schema.ToolCall {
		return schema.ToolCall{ID: id, Type: "function", Function: schema.FunctionCall{Name: "search_document", Arguments: `{"query":"` + q + `"}`}}
	}
	llm := &scriptedChat{replies: []*schema.Message{
		schema.AssistantMessage("", []schema.ToolCall{call("a", "地点"), call("b", "时间")}),
		schema.AssistantMessage("", []schema.ToolCall{call("c", "地点")}), stoppedReply("读取失败")}}
	count := 0
	runner := New(llm, func(_ RunRequest, _ *citation.Registry) (Tools, error) {
		doc := documenttool.New(func(context.Context, documenttool.Query) tool.Result {
			count++
			return tool.Result{Status: "read_error", Message: "读取失败"}
		})
		reg, err := tool.NewRegistry(doc)
		return Tools{Registry: reg}, err
	})
	result, err := runner.Run(t.Context(), RunRequest{Messages: []*schema.Message{schema.UserMessage("查询时间和地点")}}, EventSink{})
	if err != nil || count != 2 || len(result.Steps) != 2 || llm.calls != 3 {
		t.Fatalf("calls=%d executed=%d steps=%v err=%v", llm.calls, count, result.Steps, err)
	}
}

func TestDocumentProgressStages(t *testing.T) {
	call := schema.AssistantMessage("", []schema.ToolCall{{ID: "doc", Type: "function", Function: schema.FunctionCall{Name: "search_document", Arguments: `{"query":"时间"}`}}})
	llm := &scriptedChat{replies: []*schema.Message{call, stoppedReply("ok"), stoppedReply("九点[D1]")}}
	runner := New(llm, func(req RunRequest, refs *citation.Registry) (Tools, error) {
		entry := documenttool.New(func(context.Context, documenttool.Query) tool.Result {
			ref := refs.Add(model.DocumentCitation{DocumentID: 7, FileName: "安排.md", StartLine: 1, EndLine: 1, Excerpt: "九点"})
			return tool.Result{Status: "ok", Documents: []model.DocumentCitation{ref}}
		})
		registry, err := tool.NewRegistry(entry)
		return Tools{Registry: registry}, err
	})
	var stages []string
	_, err := runner.Run(t.Context(), RunRequest{Scope: RunScope{RequestID: "test", DocumentIDs: []uint{7}}, Question: "时间", Messages: []*schema.Message{schema.UserMessage("时间")}}, EventSink{Progress: func(stage, input, msg string) error { stages = append(stages, msg); return nil }})
	if err != nil || !slices.Equal(stages, []string{"正在生成回答", "正在查找相关资料", "正在筛选相关段落", "正在整理回答"}) {
		t.Fatal(stages, err)
	}
}

func TestStandaloneDefinitionStream(t *testing.T) {
	q := "请简单解释哈希表。"
	req := RunRequest{Question: q, Messages: []*schema.Message{schema.UserMessage(q)}, Stream: true, AllowDirectReuse: true}
	llm := &scriptedChat{}
	var chunks []string
	got, err := New(llm, nil).Run(t.Context(), req, EventSink{Delta: func(s string) error { chunks = append(chunks, s); return nil }})
	if err != nil || got.Content != "完整回答" || len(chunks) != 2 || llm.calls != 1 {
		t.Fatal(got, chunks, err)
	}
	for _, change := range []func(*RunRequest){
		func(r *RunRequest) { r.Stream = false }, func(r *RunRequest) { r.AllowDirectReuse = false },
		func(r *RunRequest) { r.Scope.DocumentIDs = []uint{7} }, func(r *RunRequest) { r.Scope.SelectedDocuments = true },
		func(r *RunRequest) { r.Messages = append(r.Messages, schema.UserMessage(q)) },
	} {
		r := req
		change(&r)
		if standaloneDefinition(r) {
			t.Fatal(r)
		}
	}
	for _, q := range []string{"解释文档内容", "解释今天的天气", "解释图片中的数字", "解释上一条历史消息", "什么是缓存，顺便查天气"} {
		req.Question = q
		req.Messages = []*schema.Message{schema.UserMessage(q)}
		if standaloneDefinition(req) {
			t.Fatal(q)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req.Question = q
	req.Messages = []*schema.Message{schema.UserMessage(q)}
	if _, err := New(llm, nil).Run(ctx, req, EventSink{Delta: func(string) error { return nil }}); err == nil || llm.calls != 1 {
		t.Fatal("cancelled stream started")
	}
}

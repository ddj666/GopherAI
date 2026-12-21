package runtime

import (
	"GopherAI/config"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	doc "GopherAI/internal/tools/document"
	"GopherAI/internal/tools/weather"
	"context"
	"github.com/cloudwego/eino/schema"
	"os"
	"strings"
	"testing"
)

func TestV225_01(t *testing.T) {
	scopeCheck(t, "只查杭州天气并查上海场报名费。", "上海", false)
}
func TestV225_02(t *testing.T) {
	scopeCheck(t, "只查杭州气温并查上海场报名费。", "上海", false)
}
func TestV225_03(t *testing.T) {
	scopeCheck(t, "只查杭州天气，顺便查上海场报名费。", "上海", false)
}
func TestV225_04(t *testing.T) {
	scopeCheck(t, "只查杭州气温并查上海场报名费。", "杭州", true)
}
func TestV225_05(t *testing.T) { scopeCheck(t, "查杭州和上海的气温。", "上海", true) }
func TestV225_06(t *testing.T) { headingCheck(t, "", "80", true) }
func TestV225_07(t *testing.T) { headingCheck(t, "报名信息", "80", true) }
func TestV225_08(t *testing.T) { headingCheck(t, "杭州场", "65", false) }

func scriptedCall(id, name, args string) *schema.Message {
	return schema.AssistantMessage("", []schema.ToolCall{{ID: id, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: args}}})
}
func scopeCheck(t *testing.T, q, city string, allow bool) {
	t.Helper()
	model := &scriptedChat{replies: []*schema.Message{scriptedCall("s", "search_document", `{"query":"报名费"}`), scriptedCall("w", "get_weather", `{"city":"`+city+`"}`), stoppedReply("无"), stoppedReply("无"), stoppedReply("无")}}
	var calls []string
	runner := New(model, func(req RunRequest, refs *citation.Registry) (Tools, error) {
		reg, err := tool.NewRegistry(doc.New(func(context.Context, doc.Query) tool.Result {
			return tool.Result{Status: "ok", Documents: []chat.Citation{refs.Add(chat.Citation{DocumentID: 105, Excerpt: "举办城市：上海。报名费：65元。"})}}
		}), weather.New("fixture", func(_ context.Context, c string) (string, error) { calls = append(calls, c); return hangzhou, nil }, func(c, id string) tool.Result { return weather.VerifySource(c, id, q, req.Messages, refs.Resolve(id)) }, refs.RecordWeather))
		return Tools{Registry: reg}, err
	})
	out, err := runner.Run(t.Context(), RunRequest{Question: q, Messages: []*schema.Message{schema.UserMessage(q)}, Scope: RunScope{DocumentIDs: []uint{105}}}, EventSink{})
	if err != nil || len(out.Steps) < 2 || out.Steps[0].Status != "ok" || out.Steps[1].Name != "get_weather" {
		t.Fatal(err, out.Steps)
	}
	if allow {
		if len(calls) != 1 || calls[0] != city || out.Steps[1].Status != "ok" {
			t.Fatal(calls, out.Steps)
		}
	} else if len(calls) != 0 || out.Steps[1].Status != "failed" {
		t.Fatal("unexpected dispatch", calls, out.Steps)
	}
}
func headingCheck(t *testing.T, heading, price string, match bool) {
	t.Helper()
	old := config.AgentSettings()
	t.Chdir(t.TempDir())
	if err := os.Mkdir("config", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("config/config.toml", []byte("[agent]\nplanningEnabled=true\nparallelEnabled=true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.InitConfig(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { config.GetConfig().Agent = old })
	const q = "请查上海场的活动地点和报名费用"
	const plan = `{"goal":"查上海场信息","tasks":[{"id":"A","name":"费用","tool":"search_document","requiredFacts":["上海|报名费"]},{"id":"B","name":"场馆","tool":"search_document","requiredFacts":["上海|活动地点"]}]}`
	text := "报名费：" + price + "元。"
	if heading != "" {
		text = "## " + heading + "\n\n" + text
	}
	var first string
	for _, stream := range []bool{false, true} {
		model := &scriptedChat{replies: []*schema.Message{scriptedCall("p", "submit_plan", plan), scriptedCall("s", "search_document", `{"query":"活动地点 报名费","taskIds":["A","B"]}`), stoppedReply("无"), stoppedReply("无")}}
		runner := New(model, func(_ RunRequest, refs *citation.Registry) (Tools, error) {
			reg, err := tool.NewRegistry(doc.New(func(context.Context, doc.Query) tool.Result {
				return tool.Result{Status: "ok", Documents: []chat.Citation{refs.Add(chat.Citation{DocumentID: 105, FileName: "上海活动.md", Heading: heading, Excerpt: text})}}
			}))
			return Tools{Registry: reg}, err
		})
		var p *chat.Plan
		var buf strings.Builder
		out, err := runner.Run(t.Context(), RunRequest{Stream: stream, Question: q, Messages: []*schema.Message{schema.UserMessage(q)}, Scope: RunScope{DocumentIDs: []uint{105}}}, EventSink{Plan: func(_ string, x *chat.Plan) error { p = x; return nil }, Delta: func(d string) error { buf.WriteString(d); return nil }})
		if err != nil || p == nil || len(p.Tasks) != 2 {
			t.Fatal(err, p)
		}
		p.Finish("completed")
		if (p.Tasks[0].Status == "completed") != match || p.Tasks[1].Status != "blocked" || !strings.Contains(out.Content, "无法确认") {
			t.Fatal(out.Content, p.Tasks)
		}
		if match {
			if len(out.Citations) != 1 || out.Citations[0].ID != "D1" || !strings.Contains(out.Content, price+"元[D1]") || len(p.Tasks[0].SourceIDs) != 1 || p.Tasks[0].SourceIDs[0] != "D1" {
				t.Fatal(out.Content)
			}
		} else if len(out.Citations) != 0 || strings.Contains(out.Content, price+"元") {
			t.Fatal(out.Content)
		}
		if stream && (first != out.Content || buf.String() != first) {
			t.Fatal("stream differs")
		}
		first = out.Content
	}
}

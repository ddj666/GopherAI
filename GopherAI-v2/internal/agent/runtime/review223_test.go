package runtime

import (
	"GopherAI/config"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	doc "GopherAI/internal/tools/document"
	"GopherAI/internal/tools/weather"
	"context"
	"fmt"
	"github.com/cloudwego/eino/schema"
	"os"
	"strings"
	"testing"
)

func TestReleaseReview223(t *testing.T) { reviewCases(t, "", false) }
func TestV224_07(t *testing.T)          { reviewCases(t, "heading_short", false) }
func TestV224_10(t *testing.T)          { reviewCases(t, "heading_control", false) }
func TestV224_24(t *testing.T)          { reviewCases(t, "heading_short", true) }
func reviewCases(t *testing.T, pick string, stream bool) {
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
	call := func(id, name, args string) schema.ToolCall {
		return schema.ToolCall{ID: id, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: args}}
	}

	const planVenue = `{"goal":"查上海场信息","tasks":[{"id":"A","name":"上海场费用","tool":"search_document","requiredFacts":["上海|报名费"]},{"id":"B","name":"上海场馆","tool":"search_document","requiredFacts":["上海|活动地点"]}]}`
	const planTime = `{"goal":"查资料","tasks":[{"id":"A","name":"报名费","tool":"search_document","requiredFacts":["报名费"]},{"id":"B","name":"开场时间","tool":"search_document","requiredFacts":["开场时间"]}]}`
	for _, tc := range []struct {
		name, q, heading, excerpt, plan, must, forbid, statuses string
	}{
		{"subject_control", "查杭州场的报名费用", "场次汇总", "杭州场报名费65元。上海场报名费调整为80元。", "", "65元", "80元", ""},
		{"subject_colon", "查杭州场的报名费用", "场次汇总", "杭州场报名费65元。上海场：报名费调整为80元。", "", "65元", "80元", ""},
		{"fee_control", "当前报名费用是多少", "", "原报名费65元，现调整为80元。", "", "80元", "65元", ""},
		{"meal_fee", "当前报名费用是多少", "", "报名费65元。餐费调整为80元。", "", "65元", "80元", ""},
		{"withdrawn", "当前报名费用是多少", "", "报名费已调整为80元。该报名费标准已作废，具体金额另行通知。", "", "无法确认", "报名费用为80元", ""},
		{"heading_control", "请查上海场的活动地点和报名费用", "上海场", "报名费：80元。", planVenue, "80元", "", "completed/blocked"},
		{"heading_short", "请查上海场的活动地点和报名费用", "上海", "报名费：80元。", planVenue, "80元", "", "completed/blocked"},
		{"scope_control", "请查上海场的报名费和时间", "杭州场", "报名费：65元。开场时间：14:30。", planTime, "", "", "blocked/blocked"},
		{"scope_clock", "请查上海场的报名费和开场时间", "杭州场", "报名费：65元。开场时间：14:30。", planTime, "", "", "blocked/blocked"},
	} {
		if pick != "" && pick != tc.name {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			args := `{"query":"活动地点 报名费 开场时间"}`
			m := &scriptedChat{}
			if tc.plan != "" {
				m.replies = append(m.replies, schema.AssistantMessage("", []schema.ToolCall{call("p", "submit_plan", tc.plan)}))
				args = `{"query":"活动地点 报名费 开场时间","taskIds":["A","B"]}`
			}
			m.replies = append(m.replies, schema.AssistantMessage("", []schema.ToolCall{call("s", "search_document", args)}), stoppedReply("模型占位"), stoppedReply("模型占位"), stoppedReply("模型占位"))
			runner := New(m, func(req RunRequest, refs *citation.Registry) (Tools, error) {
				excerpt := tc.excerpt
				if tc.heading != "" {
					excerpt = "## " + tc.heading + "\n" + excerpt
				}
				reg, err := tool.NewRegistry(doc.New(func(_ context.Context, _ doc.Query) tool.Result {
					return tool.Result{Status: "ok", Documents: []chat.Citation{refs.Add(chat.Citation{DocumentID: 105, FileName: "杭州与上海场次汇总.md", Heading: tc.heading, Excerpt: excerpt})}}
				}))
				return Tools{Registry: reg}, err
			})
			var p *chat.Plan
			var buf strings.Builder

			out, err := runner.Run(t.Context(), RunRequest{Stream: stream, Question: tc.q, Messages: []*schema.Message{schema.UserMessage(tc.q)}, Scope: RunScope{DocumentIDs: []uint{105}}}, EventSink{Delta: func(delta string) error { buf.WriteString(delta); return nil }, Plan: func(_ string, x *chat.Plan) error { p = x; return nil }})
			if err != nil {
				t.Fatal(err)
			}
			if stream {
				t.Logf("delta=%q", buf.String())
				if buf.String() != out.Content {
					t.Fatal("stream mismatch")
				}
			}
			if tc.must == "80元" && (len(out.Citations) != 1 || out.Citations[0].ID != "D1" || !strings.Contains(out.Content, "[D1]")) {
				t.Error("missing price citation")
			}
			statuses := ""
			if p != nil {
				p.Finish("completed")
				var all []string
				for _, v := range p.Tasks {
					all = append(all, v.Status)
					t.Log(v.ID, v.RequiredFacts, v.Status, v.SourceIDs)
				}
				statuses = strings.Join(all, "/")
			}
			t.Logf("q=%s result=%q refs=%d statuses=%s", tc.q, out.Content, len(out.Citations), statuses)
			if len(out.Steps) == 0 || out.Steps[0].Status != "ok" {
				t.Fatal("no document")
			}
			if tc.statuses != "" && statuses != tc.statuses {
				t.Errorf("want %s", tc.statuses)
			}
			if tc.must != "" && !strings.Contains(out.Content, tc.must) || tc.forbid != "" && strings.Contains(out.Content, tc.forbid) {
				t.Errorf("want %q, avoid %q", tc.must, tc.forbid)
			}
		})
	}
	if pick != "" {
		return
	}
	for _, tc := range []struct {
		name, q, city, source string
		want                  int
	}{
		{"explicit_control", "只查杭州的天气，顺便查一下通知里的报名费。", "上海", "D1", 0},
		{"background_doc", "只查杭州的天气，顺便查一下通知里的城市。", "上海", "D1", 0},
		{"background_temperature", "只查杭州气温，顺便查上海场报名费。", "上海", "", 0},
		{"temperature_control", "只查杭州气温，顺便查上海场报名费。", "杭州", "", 1},
		{"mixed_positive", "查杭州的天气，再查通知里举办地的天气。", "上海", "D1", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := fmt.Sprintf(`{"city":%q,"sourceRef":%q}`, tc.city, tc.source)
			m := &scriptedChat{replies: []*schema.Message{schema.AssistantMessage("", []schema.ToolCall{call("s", "search_document", `{"query":"城市 报名费"}`)}), schema.AssistantMessage("", []schema.ToolCall{call("w", "get_weather", args)}), stoppedReply("模型占位"), stoppedReply("模型占位"), stoppedReply("模型占位")}}
			var cities []string
			runner := New(m, func(req RunRequest, refs *citation.Registry) (Tools, error) {
				reg, err := tool.NewRegistry(doc.New(func(_ context.Context, _ doc.Query) tool.Result {
					return tool.Result{Status: "ok", Documents: []chat.Citation{refs.Add(chat.Citation{DocumentID: 105, FileName: "活动通知.md", Heading: "活动安排", Excerpt: "举办城市：上海。报名费：65元。"})}}
				}), weather.New("fixture", func(c context.Context, city string) (string, error) {
					cities = append(cities, city)
					return hangzhou, nil
				}, func(city, source string) tool.Result {
					return weather.VerifySource(city, source, req.Question, req.Messages, refs.Resolve(source))
				}, refs.RecordWeather))
				return Tools{Registry: reg}, err
			})
			out, err := runner.Run(t.Context(), RunRequest{Question: tc.q, Messages: []*schema.Message{schema.UserMessage(tc.q)}, Scope: RunScope{DocumentIDs: []uint{105}}}, EventSink{})
			if err != nil {
				t.Fatal(err)
			}
			if len(out.Steps) == 0 || out.Steps[0].Status != "ok" {
				t.Fatal("no document")
			}
			t.Logf("q=%s weather=%v", tc.q, cities)
			if len(cities) != tc.want {
				t.Errorf("want %d dispatches", tc.want)
			}
		})
	}
}

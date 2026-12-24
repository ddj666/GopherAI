package runtime

import (
	"GopherAI/config"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	doc "GopherAI/internal/tools/document"
	"GopherAI/internal/tools/weather"
	"context"
	eino "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"os"
	"slices"
	"strings"
	"testing"
)

const question230 = "请先制定任务计划，分别核对活动举办城市、签到时间、最近地铁站，再查举办城市现在的天气。"
const meeting230 = "# 秋季技术交流会\n举办城市为杭州，会场为西湖厅。\n9 月 18 日 09:00 签到，09:30 开场。\n17:00 活动结束。"
const plan230 = `{"goal":"核实日程及天气","tasks":[
{"id":"T1","name":"活动举办城市","tool":"search_document","requiredFacts":["活动举办城市"]},
{"id":"T2","name":"签到时间","tool":"search_document","requiredFacts":["活动签到时间"]},
{"id":"T3","name":"最近地铁站","tool":"search_document","requiredFacts":["活动场地最近地铁站"]},
{"id":"T4","name":"举办城市天气","tool":"get_weather","requiredFacts":["举办城市"],"dependsOn":["T1"],"inputFrom":{"city":"T1.city"}}]}`

type hostile230 struct{ scriptedChat }

func (s *hostile230) WithTools(_ []*schema.ToolInfo) (eino.ToolCallingChatModel, error) {
	return s, nil
}

func TestV230Dispatch(t *testing.T) {
	for _, c := range []struct {
		id, md, city, src, status string
		count                     int
		err                       error
	}{
		{"IC19", meeting230, "杭州市", "D1", "completed", 1, nil},
		{"IC20", "09:00 签到。", "杭州", "D1", "blocked", 0, nil},
		{"IC21", meeting230 + "上海出发。", "上海", "D1", "blocked", 0, nil},
		{"IC22", meeting230, "杭州", "D2", "blocked", 0, nil},
		{"IC23", meeting230, "杭州", "D1", "failed", 1, context.DeadlineExceeded},
	} {
		t.Run(c.id, func(t *testing.T) {
			out, p, calls := replay230(t, false, c.md, c.city, c.src, c.err)
			if len(calls) != c.count || p.Tasks[3].Status != c.status || c.err != nil && strings.Contains(out.Content, "5.0°C") {
				t.Fatal(p.Tasks, calls, out.Steps)
			}
		})
	}
}
func (s *hostile230) Stream(context.Context, []*schema.Message, ...eino.Option) (*schema.StreamReader[*schema.Message], error) {
	return schema.StreamReaderFromArray([]*schema.Message{schema.AssistantMessage("补充：举办城市上", nil), stoppedReply("海[D1]，签到时间09:30[D1]")}), nil
}

func replay230(t *testing.T, stream bool, md, city, source string, failure error, extra ...string) (RunResult, *chat.Plan, []string) {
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
	msg := func(id, name, args string) *schema.Message {
		return schema.AssistantMessage("", []schema.ToolCall{{ID: id, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: args}}})
	}
	m := &hostile230{}
	m.replies = []*schema.Message{msg("p", "submit_plan", plan230), msg("s", "search_document", `{"taskIds":["T1","T2","T3"],"query":"举办城市 签到时间 最近地铁站"}`), msg("w", "get_weather", `{"taskIds":["T4"],"city":"`+city+`","sourceRef":"`+source+`"}`)}
	for range 6 {
		m.replies = append(m.replies, stoppedReply("补充：举办城市上海[D1]，签到时间09:30[D1]"))
	}
	var calls []string
	runner := New(m, func(req RunRequest, refs *citation.Registry) (Tools, error) {
		reg, err := tool.NewRegistry(doc.New(func(context.Context, doc.Query) tool.Result {
			return tool.Result{Status: "ok", Documents: []chat.Citation{
				refs.Add(chat.Citation{DocumentID: 105, FileName: "会议日程.md", Excerpt: md, StartLine: 1, EndLine: 4}),
				refs.Add(chat.Citation{DocumentID: 208, FileName: "交通指南.txt", Excerpt: "秋季技术交流会交通指南\n最近地铁站为凤起路站，从 A 口步行约 8 分钟。\n主班车出发地为上海。", StartLine: 1, EndLine: 3}),
			}}
		}), weather.New("fixture", func(_ context.Context, c string) (string, error) { calls = append(calls, c); return hangzhou, failure }, func(c, s string) tool.Result { return weather.VerifySource(c, s, req.Question, nil, refs.Resolve(s)) }, refs.RecordWeather))
		return Tools{Registry: reg}, err
	})
	var plan *chat.Plan
	var buf strings.Builder
	q := question230 + strings.Join(extra, "")
	out, err := runner.Run(t.Context(), RunRequest{Stream: stream, Question: q, Scope: RunScope{DocumentIDs: []uint{105, 208}, ExecutionID: "sample"}, Messages: []*schema.Message{schema.UserMessage(q)}}, EventSink{Plan: func(_ string, p *chat.Plan) error { plan = p; return nil }, Delta: func(s string) error { buf.WriteString(s); return nil }})
	if err != nil || plan == nil || len(plan.Tasks) != 4 {
		t.Fatal(err, plan, out.Steps)
	}
	plan.Finish("completed")
	if stream && buf.String() != out.Content {
		t.Fatal("stream differs", buf.String(), out.Content)
	}
	return out, plan, calls
}

func TestV230PlannedWeatherDependency(t *testing.T) {
	out, p, calls := replay230(t, false, meeting230, "杭州", "D1", nil)
	if p.Status != "completed" || !slices.Equal(calls, []string{"杭州"}) {
		t.Fatal(p.Tasks, calls, out.Steps)
	}
}
func TestV230MixedAnswerConsistency(t *testing.T) {
	for _, stream := range []bool{false, true} {
		out, _, _ := replay230(t, stream, meeting230, "杭州", "D1", nil)
		for _, want := range []string{"杭州", "09:00", "凤起路站", "5.0°C"} {
			if !strings.Contains(out.Content, want) {
				t.Errorf("missing %s: %s", want, out.Content)
			}
		}
		if strings.Contains(out.Content, "上海") || strings.Contains(out.Content, "09:30") || len(out.Citations) != 2 {
			t.Error(out.Content)
		}
	}
}

func TestV230RecoveryAndExtra(t *testing.T) {
	for _, stream := range []bool{false, true} {
		bad, p, _ := replay230(t, stream, meeting230, "杭州", "D1", os.ErrDeadlineExceeded)
		if p.Tasks[3].Status != "failed" || strings.Contains(bad.Content, "5.0°C") || !strings.Contains(bad.Content, "09:00") {
			t.Fatal(p, bad.Content)
		}
		ok, p, calls := replay230(t, stream, meeting230, "杭州", "D1", nil, "请另给出出行建议。")
		if p.Status != "completed" || len(calls) != 1 || strings.Contains(ok.Content, "上海") || strings.Contains(ok.Content, "09:30") || !strings.Contains(ok.Content, "5.0°C") {
			t.Fatal(p, ok.Content)
		}
	}
}

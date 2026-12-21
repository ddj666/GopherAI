package runtime

import (
	"GopherAI/config"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/data/rag"
	"GopherAI/internal/domain/chat"
	doc "GopherAI/internal/tools/document"
	"GopherAI/internal/tools/weather"
	"GopherAI/model"
	"context"
	"github.com/cloudwego/eino/schema"
	"os"
	"slices"
	"strings"
	"testing"
)

type fixture226 struct{ d model.Document }

func (d fixture226) PinnedMetadata(context.Context, int64, []uint) ([]model.Document, error) {
	return []model.Document{d.d}, nil
}
func (d fixture226) LoadSections(context.Context, int64, []uint) ([]rag.Snapshot, error) {
	return []rag.Snapshot{{Document: d.d, Sections: rag.Split(d.d.Content, true)}}, nil
}
func (d fixture226) LoadShortContent(context.Context, int64, uint) (string, error) {
	return d.d.Content, nil
}

type scenario226 struct {
	name, q, md, city string
	allowed           bool
}

func TestV226_01(t *testing.T) {
	run226(t, scenario226{"title_plain", "请查上海场的活动地点和报名费用", "## 报名信息\n\n报名费：65元。", "", true})
}
func TestV226_02(t *testing.T) {
	run226(t, scenario226{"title_conflict", "请查上海场的活动地点和报名费用", "## 杭州场\n\n报名费：65元。", "", false})
}
func TestV226_03(t *testing.T) {
	run226(t, scenario226{"title_child", "请查上海场的活动地点和报名费用", "## 杭州场\n\n### 报名信息\n\n报名费：65元。", "", false})
}
func TestV226_04(t *testing.T) {
	run226(t, scenario226{"fee_one", "只查杭州天气和上海场的报名费。", "上海场报名费65元。", "上海", false})
}
func TestV226_05(t *testing.T) {
	run226(t, scenario226{"fee_list", "只查杭州天气和上海、南京两场的报名费。", "上海场报名费65元。南京场报名费80元。", "上海", false})
}
func TestV226_06(t *testing.T) {
	run226(t, scenario226{"fee_list_nanjing", "只查杭州天气和上海、南京两场的报名费。", "上海场报名费65元。南京场报名费80元。", "南京", false})
}
func TestV226_07(t *testing.T) {
	run226(t, scenario226{"fee_list_hangzhou", "只查杭州天气和上海、南京两场的报名费。", "上海场报名费65元。南京场报名费80元。", "杭州", true})
}
func TestV226_08(t *testing.T) {
	run226(t, scenario226{"fee_list_verb", "只查杭州天气并查上海、南京两场的报名费。", "上海场报名费65元。南京场报名费80元。", "上海", false})
}
func run226(t *testing.T, tc scenario226) { execute226(t, tc, false) }
func execute226(t *testing.T, tc scenario226, stream bool) RunResult {
	t.Helper()
	d := fixture226{model.Document{ID: 105, FileName: "上海活动.md", Content: tc.md, SizeBytes: len(tc.md)}}
	msg := func(id, name, args string) *schema.Message {
		return schema.AssistantMessage("", []schema.ToolCall{{ID: id, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: args}}})
	}
	m := &scriptedChat{replies: []*schema.Message{msg("s", "search_document", `{"query":"报名费"}`)}}
	var plan *chat.Plan
	if tc.name == "planned" {
		city := "上海"
		if tc.allowed {
			city = "杭州"
		}
		args := strings.ReplaceAll(`{"goal":"查上海场信息","tasks":[{"id":"A","name":"费用","tool":"search_document","requiredFacts":["上海|报名费"]},{"id":"B","name":"场馆","tool":"search_document","requiredFacts":["上海|活动地点"]}]}`, "上海", city)
		m.replies = []*schema.Message{msg("p", "submit_plan", args), msg("s", "search_document", `{"query":"活动地点 报名费","taskIds":["A","B"]}`)}
	}
	if tc.city != "" {
		m.replies = append(m.replies, msg("w", "get_weather", `{"city":"`+tc.city+`"}`))
	}
	m.replies = append(m.replies, stoppedReply("模型占位"), stoppedReply("模型占位"), stoppedReply("模型占位"))
	var calls []string
	runner := New(m, func(req RunRequest, refs *citation.Registry) (Tools, error) {
		search := doc.NewSearch(d, refs.Add, 0, false, req.Scope.DocumentIDs)
		reg, err := tool.NewRegistry(doc.New(search.Execute), weather.New("fixture", func(_ context.Context, c string) (string, error) { calls = append(calls, c); return hangzhou, nil }, func(city, source string) tool.Result {
			return weather.VerifySource(city, source, req.Question, req.Messages, refs.Resolve(source))
		}, refs.RecordWeather))
		return Tools{Registry: reg}, err
	})
	var buf strings.Builder
	out, err := runner.Run(t.Context(), RunRequest{Stream: stream, Question: tc.q, Messages: []*schema.Message{schema.UserMessage(tc.q)}, Scope: RunScope{DocumentIDs: []uint{105}}}, EventSink{Plan: func(_ string, p *chat.Plan) error { plan = p; return nil }, Delta: func(s string) error { buf.WriteString(s); return nil }})
	if stream && buf.String() != out.Content {
		t.Fatal("stream mismatch")
	}
	if tc.name == "planned" {
		if plan == nil || len(plan.Tasks) != 2 {
			t.Fatal(err, plan)
		}
		plan.Finish("completed")
		if plan.Tasks[1].Status != "blocked" || (plan.Tasks[0].Status == "completed") != tc.allowed || tc.allowed && !slices.Equal(plan.Tasks[0].SourceIDs, []string{"D1"}) || !tc.allowed && len(plan.Tasks[0].SourceIDs) != 0 {
			t.Fatal(plan.Tasks)
		}
	}
	if err != nil || len(out.Steps) == 0 || out.Steps[0].Status != "ok" {
		t.Fatal(err, out.Steps)
	}
	t.Logf("name=%s answer=%q calls=%v", tc.name, out.Content, calls)
	for _, c := range out.Citations {
		t.Logf("cite=%s %s line=%d-%d text=%q", c.ID, c.Heading, c.StartLine, c.EndLine, c.Excerpt)
	}
	if tc.city != "" {
		if len(out.Steps) < 2 || out.Steps[1].Name != "get_weather" {
			t.Fatal("missing tool attempt")
		}
		if tc.allowed && (len(calls) != 1 || calls[0] != tc.city || out.Steps[1].Status != "ok") || !tc.allowed && (len(calls) != 0 || out.Steps[1].Status != "failed") {
			t.Errorf("unexpected dispatch: %v", calls)
		}
	} else if strings.Contains(out.Content, "65元") != tc.allowed || strings.Contains(out.Content, "模型占位") {
		t.Error("wrong fee result")
	}
	return out
}

const nested226 = "## 杭州场\n\n### 报名信息\n\n报名费：65元。"

func TestV226_09(t *testing.T) {
	out := execute226(t, scenario226{"nested", "请查杭州场的报名费用是多少。", nested226, "", true}, false)
	if len(out.Citations) != 1 || !strings.Contains(out.Content, "杭州场报名费用为65元[D1]") {
		t.Fatal(out.Content)
	}
	c := out.Citations[0]
	if c.ID != "D1" || c.Heading != "报名信息" || c.StartLine != 3 || c.EndLine != 5 || c.Excerpt != "### 报名信息\n\n报名费：65元。" || c.Headings.Path[1] != "杭州场" {
		t.Fatal(c)
	}
}
func TestV226_16(t *testing.T) {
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

	for _, city := range []string{"上海", "杭州"} {
		tc := scenario226{"planned", "请查" + city + "场的活动地点和报名费用", nested226, "", city == "杭州"}
		a, b := execute226(t, tc, false), execute226(t, tc, true)
		if a.Content != b.Content || !slices.Equal(a.Citations, b.Citations) || !strings.Contains(a.Content, "未找到"+city+"场活动地点") || !tc.allowed && len(a.Citations) != 0 {
			t.Fatal(a.Content, b.Content)
		}
	}
}

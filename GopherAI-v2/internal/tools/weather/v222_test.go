package weather

import (
	"GopherAI/config"
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"context"
	"github.com/cloudwego/eino/schema"
	"testing"
)

func TestV222E08(t *testing.T) {
	q := "根据通知查活动举办地天气"
	n := 0
	entry := New("", func(context.Context, string) (string, error) { n++; return "晴", nil }, func(city, src string) tool.Result { return VerifySource(city, src, q, nil, nil) }, nil)
	reg, _ := tool.NewRegistry(entry, tool.Entry{Definition: &schema.ToolInfo{Name: "search_document"}, Prepare: func(string) (tool.Call, tool.Result) {
		return tool.Call{Execute: func(context.Context, int) tool.Result { return tool.Result{Status: "ok"} }}, tool.Result{}
	}})
	batch, err := executor.New(config.AgentConfig{ParallelEnabled: true}).Run(t.Context(), reg, []executor.Request{{Name: "search_document"}, {Name: "get_weather", Arguments: `{"city":"南京"}`}}, 1)
	if err != nil || n != 0 || batch.Items[0].Result.Status != "ok" || batch.Items[1].Result.Status != "invalid" {
		t.Fatal(err, n)
	}
}
func TestV222E10(t *testing.T) {
	q := "比较杭州和南京活动的费用及当地天气"
	for _, city := range []string{"杭州", "南京"} {
		if VerifySource(city, "", q, nil, nil).Status != "" {
			t.Fatal(city)
		}
		if planner.ValidateWeatherDependencies([]chat.Task{{Tool: "get_weather", RequiredFacts: []string{city}}}, q, true) != nil {
			t.Fatal(city)
		}
	}
}
func TestV222E11(t *testing.T) {
	for _, tc := range []struct {
		prev, q string
		ok      bool
	}{
		{"帮我查杭州天气", "那里下雨吗", true}, {"杭州和南京天气", "那里下雨吗", false}, {"杭州天气", "根据通知查询举办城市天气", false}, {"杭州天气", "天气如何", false}} {
		history := []*schema.Message{schema.UserMessage(tc.prev), schema.AssistantMessage("南京晴", nil), schema.UserMessage(tc.q)}
		if (VerifySource("杭州", "", tc.q, history, nil).Status == "") != tc.ok || VerifySource("南京", "", tc.q, history, nil).Status == "" {
			t.Fatal(tc)
		}
	}
}
func TestV222E12(t *testing.T) {
	refs := map[string]*chat.Citation{"D1": {ID: "D1", Excerpt: "举办城市：杭州"}, "D2": {ID: "D2", Heading: "活动举办城市", Excerpt: "班车从杭州出发"}, "D3": {ID: "D3", Excerpt: "不在杭州举办"}, "D4": {ID: "D4", Excerpt: "举办城市：上海"}}
	count := 0
	entry := New("", func(context.Context, string) (string, error) { count++; return "晴", nil }, func(city, src string) tool.Result {
		return VerifySource(city, src, "通知中的举办地天气", nil, refs[src])
	}, func(string, string) {})
	reg, _ := tool.NewRegistry(entry)
	e := executor.New(config.AgentConfig{})
	for _, id := range []string{"D1", "D2", "D3", "D4", "D5", "D1"} {
		b, err := e.Run(t.Context(), reg, []executor.Request{{Name: "get_weather", Arguments: `{"city":"杭州","sourceRef":"` + id + `"}`}}, 1)
		if err != nil || (b.Items[0].Result.Status == "ok") != (id == "D1") {
			t.Fatal(id, err)
		}
	}
	if count != 1 {
		t.Fatal(count)
	}
}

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
	"testing"
)

func TestEvidenceReleaseProbe(t *testing.T) {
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
	run := func(t *testing.T, q, raw string, ref chat.Citation, requested []schema.ToolCall, follow ...schema.ToolCall) (*chat.Plan, []string) {
		m := &scriptedChat{replies: []*schema.Message{schema.AssistantMessage("", []schema.ToolCall{call("plan", "submit_plan", raw)}), schema.AssistantMessage("", requested), stoppedReply("无"), stoppedReply("无"), stoppedReply("无")}}
		if len(follow) > 0 {
			m.replies[2] = schema.AssistantMessage("", follow)
		}
		var cities []string
		runner := New(m, func(req RunRequest, refs *citation.Registry) (Tools, error) {
			reg, err := tool.NewRegistry(doc.New(func(_ context.Context, _ doc.Query) tool.Result {
				return tool.Result{Status: "ok", Documents: []chat.Citation{refs.Add(ref)}}
			}), weather.New("fixture", func(c context.Context, city string) (string, error) {
				cities = append(cities, city)
				return hangzhou, nil
			}, func(city, source string) tool.Result {
				return weather.VerifySource(city, source, req.Question, req.Messages, refs.Resolve(source))
			}, refs.RecordWeather))
			return Tools{Registry: reg}, err
		})
		var p *chat.Plan
		out, err := runner.Run(t.Context(), RunRequest{Question: q, Messages: []*schema.Message{schema.UserMessage(q)}, Scope: RunScope{DocumentIDs: []uint{105}}}, EventSink{Plan: func(_ string, x *chat.Plan) error { p = x; return nil }})
		if err != nil {
			t.Fatal(err)
		}
		if p == nil {
			t.Logf("no accepted plan; weather=%v", cities)
			return nil, cities
		}
		p.Finish("completed")
		t.Logf("status=%s, steps=%d, weather=%v, answer=%s", p.Status, len(out.Steps), cities, out.Content)
		for _, v := range p.Tasks {
			t.Log(v.ID, v.Name, v.Status, v.SourceIDs)
		}
		return p, cities
	}
	t.Run("city_with_unrequested_venue", func(t *testing.T) {
		raw := `{"goal":"查举办城市天气","tasks":[{"id":"T1","name":"查城市","tool":"search_document","requiredFacts":["举办城市","活动举办地点"]},{"id":"T2","name":"查天气","tool":"get_weather","requiredFacts":["举办城市"],"dependsOn":["T1"],"inputFrom":{"city":"T1.city"}}]}`
		ref := chat.Citation{DocumentID: 105, Excerpt: "举办城市：杭州。主班车从上海出发。"}
		p, cities := run(t, "根据通知查举办城市天气，不要查班车出发地", raw, ref, []schema.ToolCall{call("s", "search_document", `{"query":"举办城市","taskIds":["T1"]}`)}, call("w", "get_weather", `{"city":"杭州","sourceRef":"D1","taskIds":["T2"]}`))
		if p == nil || p.Status != "completed" || len(cities) != 1 || cities[0] != "杭州" {
			t.Fatal("missing city observation")
		}
	})
	fields := `{"goal":"比较活动","tasks":[{"id":"A","name":"杭州","tool":"search_document","requiredFacts":["杭州|举办城市","杭州|活动地点"]},{"id":"B","name":"上海","tool":"search_document","requiredFacts":["上海|举办城市","上海|活动地点"]}]}`
	docs := []schema.ToolCall{call("s", "search_document", `{"query":"活动地点 举办城市","taskIds":["A","B"]}`)}
	cause := chat.Citation{DocumentID: 105, FileName: "杭州与上海活动汇总.md", Heading: "杭州场", Excerpt: "举办城市：杭州。活动地点：杭州国际会议中心。"}
	t.Run("shared_title", func(t *testing.T) {
		p, _ := run(t, "比较杭州和上海两场活动的举办城市和活动地点", fields, cause, docs)
		if p == nil || p.Tasks[1].Status == "completed" || p.Tasks[0].Status != "completed" {
			t.Error("Shanghai completed with Hangzhou only")
		}
	})
	t.Run("separate_title_control", func(t *testing.T) {
		ref := cause
		ref.FileName = "杭州活动.md"
		p, _ := run(t, "比较杭州和上海两场活动的举办城市和活动地点", fields, ref, docs)
		if p == nil || p.Tasks[1].Status == "completed" || p.Tasks[0].Status != "completed" {
			t.Fatal("bad control")
		}
	})
	t.Run("fee", func(t *testing.T) {
		p, _ := run(t, "查询资料里的报名费和开场时间", `{"goal":"报名","tasks":[{"id":"A","name":"报名费","tool":"search_document","requiredFacts":["报名费"]},{"id":"B","name":"开场时间","tool":"search_document","requiredFacts":["开场时间"]}]}`, chat.Citation{DocumentID: 105, FileName: "活动.md", Excerpt: "报名费：65 元。开场时间：14:30。"}, []schema.ToolCall{call("s", "search_document", `{"query":"报名费 开场时间","taskIds":["A","B"]}`)})
		if p == nil || p.Tasks[0].Status != "completed" {
			t.Error("exact label missed")
		}
	})
	t.Run("weather_without_predecessor", func(t *testing.T) {
		_, cities := run(t, "请先从资料找出举办城市，然后查询该城市当前的天气", `{"goal":"查天气","tasks":[{"id":"A","name":"找城市","tool":"search_document","requiredFacts":["#1|举办城市"]},{"id":"B","name":"查询当地天气","tool":"get_weather","requiredFacts":["天气"]}]}`, cause, []schema.ToolCall{call("w", "get_weather", `{"city":"南京","taskIds":["B"]}`), call("s", "search_document", `{"query":"举办城市","taskIds":["A"]}`)})
		if len(cities) > 0 {
			t.Error("weather called before obtaining any city evidence")
		}
	})
	t.Run("only_shanghai", func(t *testing.T) {
		ref := cause
		ref.Excerpt = "举办城市：杭州。活动地点：杭州国际会议中心。报名费：65 元。"
		p, _ := run(t, "请制定计划，查一下上海场的活动地点和报名费用", `{"goal":"查上海场信息","tasks":[{"id":"A","name":"上海场馆","tool":"search_document","requiredFacts":["上海|活动地点"]},{"id":"B","name":"上海场费用","tool":"search_document","requiredFacts":["上海|报名费"]}]}`, ref, []schema.ToolCall{call("s", "search_document", `{"query":"活动地点 报名费用","taskIds":["A","B"]}`)})
		if p == nil || (p.Tasks[0].Status == "completed" || p.Tasks[1].Status == "completed") {
			t.Error("Shanghai fields completed from Hangzhou section")
		}
	})
	t.Run("free_ended", func(t *testing.T) {
		p, _ := run(t, "查询资料里的报名费和开场时间", `{"goal":"报名","tasks":[{"id":"A","name":"报名费","tool":"search_document","requiredFacts":["报名费"]},{"id":"B","name":"开场时间","tool":"search_document","requiredFacts":["开场时间"]}]}`, chat.Citation{DocumentID: 105, FileName: "活动.md", Excerpt: "本次活动不再免费报名，具体金额另行通知。开场时间：14:30。"}, []schema.ToolCall{call("s", "search_document", `{"query":"报名费 开场时间","taskIds":["A","B"]}`)})
		if p == nil || p.Tasks[0].Status == "completed" || p.Tasks[1].Status != "completed" {
			t.Error("fee is unknown, time is known")
		}
	})
	for _, tc := range []struct {
		name, q, city string
		want          int
	}{
		{"role_control", "根据通知查举办城市的天气。", "上海", 0},
		{"role_host", "根据通知查举办城市的天气，不要查班车出发地。", "杭州", 1},
		{"role_mixed", "根据通知查举办城市的天气，不要查班车出发地。", "上海", 0},
		{"explicit_target", "只查杭州的天气，顺便帮我查一下通知里的报名费。", "上海", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptedChat{replies: []*schema.Message{schema.AssistantMessage("", []schema.ToolCall{call("s", "search_document", `{"query":"举办城市 报名费"}`)}), schema.AssistantMessage("", []schema.ToolCall{call("w", "get_weather", `{"city":"`+tc.city+`","sourceRef":"D1"}`)}), stoppedReply("无"), stoppedReply("无"), stoppedReply("无")}}
			var cities []string
			runner := New(m, func(req RunRequest, refs *citation.Registry) (Tools, error) {
				reg, err := tool.NewRegistry(doc.New(func(_ context.Context, _ doc.Query) tool.Result {
					return tool.Result{Status: "ok", Documents: []chat.Citation{refs.Add(chat.Citation{DocumentID: 105, FileName: "活动通知.md", Heading: "活动安排", Excerpt: "举办城市：杭州。班车从上海出发。报名费：65 元。"})}}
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
			t.Logf("q=%s weather=%v answer=%s", tc.q, cities, out.Content)
			if len(cities) != tc.want {
				t.Error("wrong weather dispatch count")
			}
		})
	}
}

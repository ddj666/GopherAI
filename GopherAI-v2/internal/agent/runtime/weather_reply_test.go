package runtime

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"github.com/cloudwego/eino/schema"
	"strings"
	"testing"
)

const hangzhou = "城市: Hangzhou\n温度: 5.0°C\n天气: 阴\n湿度: 76%\n风速: 13.0 km/h\n"

func TestWeatherMeasurementsBeforeDelivery(t *testing.T) {
	refs := citation.New([]uint{1})
	refs.Add(chat.Citation{DocumentID: 1, Excerpt: "活动在杭州，19:48散场，退款 50%。"})
	steps := []chat.ToolStep{
		{Name: "get_weather", Status: "ok", Input: "杭州", Output: hangzhou, SourceRef: "D1"},
		{Name: "get_weather", Status: "ok", Input: "上海", Output: "城市: Shanghai\n温度: -1.5°C\n天气: 晴\n湿度: 52%\n风速: 0.0 km/h"},
	}
	chunks := []string{"补充：杭州湿度 6", "7%，风速 31 km/h。\n补充：19:48 散场，退款 50% [D", "1]。\n补充：建议带伞。"}
	raw := strings.Join(chunks, "")
	ordinary, cites, err := generateFinalReply(t.Context(), "test", &scriptedChat{replies: []*schema.Message{stoppedReply(raw)}}, refs, new(int), nil, "", nil, steps)
	if err != nil || len(cites) != 1 {
		t.Fatalf("ordinary %v %v", cites, err)
	}
	want := "杭州 [D1]，当前天气为阴，气温 5.0°C，湿度 76%，风速 13.0 km/h。\n\n上海，当前天气为晴，气温 -1.5°C，湿度 52%，风速 0.0 km/h。\n\n19:48 散场，退款 50% [D1]。\n\n建议带伞。"
	if ordinary != want {
		t.Fatalf("got %q", ordinary)
	}
	var emitted strings.Builder
	llm := citationStreamModel{chunks: []*schema.Message{schema.AssistantMessage(chunks[0], nil), schema.AssistantMessage(chunks[1], nil), stoppedReply(chunks[2])}}
	saved, cites, err := generateFinalReply(t.Context(), "test", llm, refs, new(int), nil, "", func(s string) error { emitted.WriteString(s); return nil }, steps)
	if err != nil || saved != ordinary || emitted.String() != saved || len(cites) != 1 {
		t.Fatalf("stream %q saved %q %v", emitted.String(), saved, err)
	}
}

func TestNoWeatherNumbersWhenUnavailable(t *testing.T) {
	for _, step := range []chat.ToolStep{
		{Name: "get_weather", Input: "杭州", Status: "failed", Output: "暂时查不到该城市的实时天气。"},
		{Name: "get_weather", Input: "杭州", Status: "ok", Output: "湿度: 567%"},
	} {
		reply, _, err := generateFinalReply(t.Context(), "test", &scriptedChat{replies: []*schema.Message{stoppedReply("补充：估计有 23°C，湿度 67%。")}}, citation.New(nil), new(int), nil, "", nil, []chat.ToolStep{step})
		if err != nil || !strings.Contains(reply, "暂时") || strings.ContainsAny(reply, "0123456789") {
			t.Fatalf("reply %q %v", reply, err)
		}
	}
}

func TestWeatherAdvice(t *testing.T) {
	if unsafeWeatherClaim("推荐晴天出行，湿度适中。") {
		t.Fatal("qualitative advice lost")
	}
	for _, s := range []string{"建议出行，温度 23°C", "推荐上海，湿度百分之九十", "建议带伞，风速９"} {
		if !unsafeWeatherClaim(s) {
			t.Fatal(s)
		}
	}
}

func TestPartialWeatherLines(t *testing.T) {
	lines := weatherLines([]chat.ToolStep{{Name: "get_weather", Input: "杭州", Status: "ok", Output: hangzhou}, {Name: "get_weather", Input: "上海", Status: "failed", Output: "工具调用超时。"}, {Name: "get_weather", Input: "南京", Status: "failed", Output: "工具阶段时间不足，未能开始查询。"}}, citation.New(nil))
	if len(lines) != 3 || lines[1] != "上海天气查询超时，暂时无法确认。" || lines[2] != "南京天气未能在时限内开始查询，暂时无法确认。" {
		t.Fatal(lines)
	}
}

func TestMixedWeatherKeepsCitedFacts(t *testing.T) {
	refs := citation.New([]uint{1})
	refs.Add(chat.Citation{DocumentID: 1, Excerpt: "签到时间 08:00"})
	text, _, err := generateFinalReply(t.Context(), "mixed", &scriptedChat{replies: []*schema.Message{stoppedReply("签到时间 08:00 [D1]\n本轮未找到价格，无法确认。\n气温 34°C [D1]")}}, refs, new(int), nil, "", nil, []chat.ToolStep{{Name: "get_weather", Input: "杭州", Status: "ok", Output: hangzhou}, {Name: "search_document", Status: "ok"}})
	if err != nil || !strings.Contains(text, "08:00") || !strings.Contains(text, "未找到") || strings.Contains(text, "34°C") {
		t.Fatal(text, err)
	}
}

func TestWeatherStepStatusSurvivesNewWording(t *testing.T) {
	for _, code := range []string{"timeout", "not_started", "unavailable", "blocked"} {
		step := (tool.Entry{}).ResultStep("get_weather", tool.Call{Input: "杭州"}, tool.Result{Status: code, Message: "服务异常"})
		if step.ErrorCode != code || step.Status != "failed" {
			t.Fatal(step)
		}
		if code == "blocked" {
			step.Output = "暂时查不到该城市的实时天气。"
		}
		lines := weatherLines([]chat.ToolStep{step}, citation.New(nil))
		if (len(lines) == 0) != (code == "blocked") {
			t.Fatalf("code=%s lines=%v", code, lines)
		}
	}
}

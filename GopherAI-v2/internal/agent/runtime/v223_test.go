package runtime

import (
	"GopherAI/internal/agent/loop"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/domain/chat"
	"strings"
	"testing"
)

func TestV223_11(t *testing.T) {
	TestV222E09(t)
	if planner.ValidateWeatherDependencies([]chat.Task{{Tool: "get_weather", RequiredFacts: []string{"天气"}}}, "查通知中的举办地天气", true) == nil {
		t.Fatal("accepted unbound weather")
	}
}

func TestCheckedDocumentReply(t *testing.T) {
	a := chat.Citation{ID: "D1", Heading: "杭州场", FileName: "杭州与上海汇总.md", Excerpt: "举办城市：杭州。活动地点：杭州国际会议中心。报名费：65元。"}
	check := func(q string, refs []chat.Citation, _ []chat.ToolStep) string {
		return checkedDocumentReply(q, loop.DocumentFacts(q, refs), nil)
	}
	got := check("请查上海场的活动地点和报名费用", []chat.Citation{a}, nil)
	if !strings.Contains(got, "无法确认") || strings.Contains(got, "65") {
		t.Fatal(got)
	}
	a.Excerpt = "本次活动不再免费报名，具体金额另行通知。开场时间：14:30。"
	got = check("当前报名费用是多少，活动几点开始", []chat.Citation{a}, nil)
	if !strings.Contains(got, "已取消") || !strings.Contains(got, "14:30") {
		t.Fatal(got)
	}
	a.Excerpt = "原报名费65元，现调整为80元"
	got = check("当前报名费是多少", []chat.Citation{a}, nil)
	if strings.Contains(got, "65") || !strings.Contains(got, "80元[D1]") {
		t.Fatal(got)
	}
}

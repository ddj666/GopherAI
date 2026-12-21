package weather

import (
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestV223_09(t *testing.T) {
	ref := &chat.Citation{ID: "D1", Excerpt: "举办地上海"}
	for _, q := range []string{"只查杭州天气，顺便查报名费用", "查询杭州天气，不要查上海天气"} {
		if VerifySource("上海", "D1", q, nil, ref).Status != "invalid" || VerifySource("杭州", "", q, nil, nil).Status != "" {
			t.Fatal(q)
		}
		if planner.ValidateWeatherDependencies([]chat.Task{{Tool: "get_weather", RequiredFacts: []string{"上海"}}}, q, true) == nil {
			t.Fatal(q)
		}
	}
}
func TestV223_12(t *testing.T) {
	TestV222E11(t)
	TestV222E12(t)
	ref := &chat.Citation{ID: "D1", Excerpt: "备用班车从杭州出发"}
	if VerifySource("杭州", "D1", "主班车出发地天气", nil, ref).Status == "" {
		t.Fatal("wrong role")
	}
}

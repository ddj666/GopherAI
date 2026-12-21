package planner

import (
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestV223_13(t *testing.T) {
	for text, want := range map[string]string{"报名费为65元": "65元", "活动报名费用人民币65元": "65元", "活动报名费为人民币100元": "100元"} {
		if got := ResolveFee(Requirement{}, []chat.Citation{{Excerpt: text}}, nil); got.Value != want || !MatchFactField("报名费", text) {
			t.Fatal(text, got)
		}
	}
}

func TestWeatherCityPrerequisites(t *testing.T) {
	for q, n := range map[string]int{"根据通知查举办城市天气，不要查班车出发地": 1, "查举办城市天气和活动地点": 2} {
		tasks := []chat.Task{{ID: "A", Tool: "search_document", RequiredFacts: []string{"举办城市", "活动举办地点"}}, {Tool: "get_weather", InputFrom: map[string]string{"city": "A.city"}}}
		ScopeWeatherInputs(tasks, q)
		if len(tasks[0].RequiredFacts) != n || tasks[0].RequiredFacts[0] != "举办城市" {
			t.Fatal(q, tasks)
		}
	}
}

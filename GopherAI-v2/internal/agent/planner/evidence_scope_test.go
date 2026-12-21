package planner

import (
	"GopherAI/internal/domain/chat"
	"fmt"
	"testing"
)

func TestV221P01(t *testing.T) {
	for _, fields := range [][2]string{{"活动地点", "举办地点"}, {"城市", "举办城市"}, {"杭州|城市", "城市"}, {"|年龄", "地点"}, {"#0|城市", "地点"}, {"杭州|", "地点"}} {
		raw := fmt.Sprintf(`{"goal":"比较","tasks":[{"id":"A","name":"杭州","tool":"search_document","requiredFacts":[%q]},{"id":"B","name":"上海","tool":"search_document","requiredFacts":[%q]}]}`, fields[0], fields[1])
		if _, err := Parse(raw, map[string]bool{"search_document": true}, nil, 8, 2); err == nil {
			t.Errorf("accepted ambiguous facts %v", fields)
		}
	}
}

func TestWeatherInputScope(t *testing.T) {
	tasks := []chat.Task{{ID: "A", Tool: "search_document", RequiredFacts: []string{"广州|报名费用"}}, {ID: "B", Tool: "get_weather", RequiredFacts: []string{"广州"}, DependsOn: []string{"A"}, InputFrom: map[string]string{"city": "A.city"}}}
	if ValidateWeatherDependencies(tasks, "广州天气", true) == nil {
		t.Fatal("explicit city must not depend on missing fee")
	}
	tasks[0].RequiredFacts = []string{"#1|举办城市"}
	if err := ValidateWeatherDependencies(tasks, "举办城市天气", true); err != nil {
		t.Fatal(err)
	}
	tasks[1].InputFrom = nil
	if ValidateWeatherDependencies(tasks, "举办城市天气", true) == nil {
		t.Fatal("missing city input")
	}
}

func TestExplicitWeatherRequired(t *testing.T) {
	docs := []chat.Task{{Tool: "search_document"}}
	if ValidateWeatherDependencies(docs, "分别查询举办城市当前的天气", true) == nil || ValidateWeatherDependencies(docs, "查资料，然后查询当地实时天气", true) == nil || ValidateWeatherDependencies(docs, "不用查询当地实时天气", true) != nil || ValidateWeatherDependencies(docs, "查询当地实时天气", false) != nil {
		t.Fatal("weather intent")
	}
}

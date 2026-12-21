package planner

import (
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestV222E07(t *testing.T) {
	q := "请先从资料找出举办城市，然后查询该城市当前的天气"
	tasks := []chat.Task{{ID: "A", Tool: "search_document", RequiredFacts: []string{"#1|举办城市"}}, {ID: "B", Tool: "get_weather", RequiredFacts: []string{"天气"}}}
	if ValidateWeatherDependencies(tasks, q, true) == nil {
		t.Error("accepted missing dependency")
	}

	tasks[0].RequiredFacts = []string{"活动|举办城市"}
	if ValidateFactScopes(tasks, 1) == nil {
		t.Fatal("accepted generic owner")
	}
	tasks[0].RequiredFacts = []string{"#1|举办城市"}
	if err := ValidateFactScopes(tasks, 1); err != nil {
		t.Fatal(err)
	}
	tasks[1].RequiredFacts = []string{"举办城市"}
	if ValidateWeatherDependencies(tasks, "请查活动通知中的举办城市天气", true) == nil {
		t.Fatal("treated field as a city")
	}
	tasks[1].DependsOn = []string{"A"}
	tasks[1].InputFrom = map[string]string{"city": "A.city"}
	if err := ValidateWeatherDependencies(tasks, q, true); err != nil {
		t.Fatal(err)
	}
	tasks[0].RequiredFacts = []string{"#1|报名费用"}
	if ValidateWeatherDependencies(tasks, q, true) == nil {
		t.Fatal("fee supplied city")
	}
}

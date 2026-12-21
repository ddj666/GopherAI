package weather

import (
	"GopherAI/config"
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"context"
	"sync/atomic"
	"testing"
)

func TestV227_16(t *testing.T) {
	const q = "上海、南京两场报名费和杭州、北京两地的天气"
	for _, city := range []string{"上海", "南京", "杭州", "北京"} {
		err := planner.ValidateWeatherDependencies([]chat.Task{{Tool: "get_weather", RequiredFacts: []string{city}}}, q, true)
		if (err == nil) != (city == "杭州" || city == "北京") {
			t.Fatal(city, err)
		}
	}
	var calls atomic.Int32
	question := "查上海天气"
	ref := &chat.Citation{ID: "D1", DocumentID: 1, Excerpt: "举办城市：上海"}
	entry := New("fixture", func(context.Context, string) (string, error) { calls.Add(1); return "晴", nil }, func(city, id string) tool.Result { return VerifySource(city, id, question, nil, ref) }, func(string, string) {})
	registry, err := tool.NewRegistry(entry)
	if err != nil {
		t.Fatal(err)
	}
	e := executor.New(config.AgentConfig{ParallelEnabled: true, ToolRetryEnabled: true})
	sh := executor.Request{Name: "get_weather", Arguments: `{"city":"上海"}`}
	warm, err := e.Run(t.Context(), registry, []executor.Request{sh}, 1)
	if err != nil || warm.Items[0].Result.Status != "ok" || calls.Load() != 1 {
		t.Fatal(warm, err)
	}
	question = q
	requests := []executor.Request{sh, {Name: "get_weather", Arguments: `{"city":"上海","sourceRef":"D1"}`}, {Name: "get_weather", Arguments: `{"city":"南京"}`}}
	for round := 2; round <= 3; round++ {
		batch, err := e.Run(t.Context(), registry, requests, round)
		if err != nil || len(batch.Items) != len(requests) || calls.Load() != 1 {
			t.Fatal(batch, err)
		}
		for _, item := range batch.Items {
			if item.Cached || item.Result.Status != "invalid" {
				t.Fatal(item)
			}
		}
	}
}

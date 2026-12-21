package loop

import (
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestTaskBinding(t *testing.T) {
	p := planning{question: "北京和广州天气", current: &chat.Plan{Tasks: []chat.Task{
		{ID: "T1", Status: "ready", Tool: "get_weather", Name: "北京天气", RequiredFacts: []string{"北京"}},
		{ID: "T2", Status: "ready", Tool: "get_weather", Name: "广州天气", RequiredFacts: []string{"广州"}},
	}}}
	for _, args := range []string{`{"city":"广州","taskIds":["T1"]}`, `{"city":"广州"}`} {
		r := executor.Request{Name: "get_weather", Arguments: args}
		p.prepare(&r)
		if r.Reject == "" {
			t.Fatal(args)
		}
	}
	if matchesSubject("#1", chat.Citation{DocumentID: 2}, []uint{1, 2}) || !matchesSubject("#2", chat.Citation{DocumentID: 2}, []uint{1, 2}) {
		t.Fatal("document binding")
	}
}

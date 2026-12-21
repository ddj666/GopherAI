package evaluation

import (
	"GopherAI/model"
	"context"
	"errors"
	"testing"
	"time"
)

func TestAgentDataset(t *testing.T) {
	for suite, count := range map[string]int{"all": 48, "agent": 30, "evidence": 3} {
		cases, err := Cases(suite)
		if err != nil || len(cases) != count {
			t.Fatal(suite, err, len(cases))
		}
		groups := map[string]int{}
		for _, c := range cases {
			if suite == "agent" {
				groups[c.Agent.Group]++
			} else if c.Agent != nil {
				t.Fatal(c.ID)
			}
		}
		if suite == "agent" {
			for k, n := range map[string]int{"documents": 6, "cities": 4, "dependency": 5, "memory": 4, "image": 3, "partial": 4, "long": 4} {
				if groups[k] != n {
					t.Fatal(groups)
				}
			}
		}
	}
}
func TestFaultScript(t *testing.T) {
	ctx := t.Context()
	f := &toolFault{spec: &FaultSpec{City: "a", Status: 503, Failures: 1}}
	if f.invoke(ctx, "b") != nil || f.invoke(ctx, "a") == nil || f.invoke(ctx, "a") != nil {
		t.Fatal("attempt isolation")
	}
	f = &toolFault{spec: &FaultSpec{DelayMS: 1000, TimeoutMS: 5}}
	if !errors.Is(f.invoke(ctx, ""), context.DeadlineExceeded) {
		t.Fatal("timeout")
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if !errors.Is(f.invoke(cancelled, ""), context.Canceled) {
		t.Fatal("cancel")
	}
	f = &toolFault{spec: &FaultSpec{DelayMS: 5}}
	start := time.Now()
	if f.invoke(ctx, "") != nil || time.Since(start) < 5*time.Millisecond {
		t.Fatal("delay")
	}
}
func TestAgentDependency(t *testing.T) {
	cases, err := Cases("agent")
	if err != nil {
		t.Fatal(err)
	}
	r := Result{Case: cases[12], WeatherCities: []string{"上海", "杭州"}}
	r.Answer.Steps = []model.ToolStep{{Name: "search_document", Status: "ok"}, {Name: "get_weather", Input: "上海", Status: "ok"}, {Name: "get_weather", Input: "杭州", Status: "ok"}}
	if !agentTools(r) {
		t.Fatal("independent cities")
	}
	r.Answer.Steps[0], r.Answer.Steps[1] = r.Answer.Steps[1], r.Answer.Steps[0]
	if agentTools(r) {
		t.Fatal("missing prerequisite")
	}
}

func TestAgentBaseline(t *testing.T) {
	n := int64(10)
	s := agentBaseline([]Result{{Metrics: map[string]any{"first_text_ms": &n, "tool_calls": 0}}, {Metrics: map[string]any{"tool_calls": float64(2)}}})
	if s.Stats["first_text_ms"].Count != 1 || s.Stats["tool_calls"].Median != 1 || len(s.Dataset) != 64 {
		t.Fatal(s)
	}
}

func TestAgentDatasetFingerprint(t *testing.T) {
	if agentBaseline(nil).Dataset != "157932e20c32d3b74f49c749e6503b42b670fed69ffcfe7884184a4bdd5997ab" {
		t.Fatal("agent dataset changed; update the baseline before comparison")
	}
}

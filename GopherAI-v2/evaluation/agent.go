package evaluation

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"time"
)

//go:embed agent_tasks.json
var agentData []byte

type AgentSpec struct {
	Group        string     `json:"group"`
	Goals        []string   `json:"goals"`
	Cities       []string   `json:"cities"`
	Dependencies []string   `json:"dependencies"`
	Expected     string     `json:"expected"`
	Fault        *FaultSpec `json:"fault"`
}
type FaultSpec struct {
	City      string `json:"city"`
	DelayMS   int    `json:"delayMs,omitempty"`
	TimeoutMS int    `json:"timeoutMs,omitempty"`
	Failures  int64  `json:"failures"`
	Status    int    `json:"status"`
}

func agentCases() ([]Case, error) {
	var cases []Case
	if err := json.Unmarshal(agentData, &cases); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, c := range cases {
		a := c.Agent
		if a == nil || c.Suite != "agent" || c.ID == "" || seen[c.ID] || len(a.Goals) < 2 || len(a.Goals) != len(c.Facts) || c.Question == "" || a.Expected != "complete" && a.Expected != "partial" {
			return nil, fmt.Errorf("invalid agent case %q", c.ID)
		}
		seen[c.ID] = true
		for _, file := range c.Documents {
			if _, err := dataset.ReadFile("fixtures/" + file); err != nil {
				return nil, err
			}
		}
	}
	return cases, nil
}

// Each simulated invocation gets its own attempt number, even under concurrent calls.
type toolFault struct {
	spec  *FaultSpec
	calls atomic.Int64
}

func (f *toolFault) invoke(ctx context.Context, key string) error {
	if f == nil || f.spec == nil || f.spec.City != key {
		return ctx.Err()
	}
	s := f.spec
	attempt := f.calls.Add(1)
	if s.TimeoutMS > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(s.TimeoutMS)*time.Millisecond)
		defer cancel()
	}
	if s.DelayMS > 0 {
		timer := time.NewTimer(time.Duration(s.DelayMS) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.Failures < 0 || attempt <= s.Failures {
		return fmt.Errorf("simulated tool status %d", s.Status)
	}
	return nil
}

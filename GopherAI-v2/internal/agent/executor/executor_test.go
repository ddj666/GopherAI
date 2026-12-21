package executor

import (
	"GopherAI/config"
	"GopherAI/internal/agent/tool"
	"context"
	"github.com/cloudwego/eino/schema"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestParallelOrder(t *testing.T) {
	var calls atomic.Int32
	reg, err := tool.NewRegistry(tool.Entry{Definition: &schema.ToolInfo{Name: "probe"}, Prepare: func(s string) (tool.Call, tool.Result) {
		return tool.Call{Key: tool.ArgumentsKey{Text: s}, Execute: func(ctx context.Context, _ int) tool.Result {
			calls.Add(1)
			time.Sleep(50 * time.Millisecond)
			return tool.Result{Status: "ok", Data: []string{s}}
		}}, tool.Result{}
	}})
	if err != nil {
		t.Fatal(err)
	}
	var medians []time.Duration
	for _, parallel := range []bool{false, true} {
		var samples []time.Duration
		for range 5 {
			e := New(config.AgentConfig{ParallelEnabled: parallel})
			var requests []Request
			for _, s := range []string{"a", "b", "c", "a"} {
				requests = append(requests, Request{Name: "probe", Arguments: s})
			}
			start := time.Now()
			batch, err := e.Run(t.Context(), reg, requests, 1)
			rows := batch.Items
			samples = append(samples, time.Since(start))
			if err != nil || len(rows) != 4 || e.Attempts() != 3 {
				t.Fatalf("attempts %d err %v", e.Attempts(), err)
			}
			for i, r := range rows {
				if r.Result.Data[0] != requests[i].Arguments {
					t.Fatal("wrong result order")
				}
			}
		}
		slices.Sort(samples)
		medians = append(medians, samples[2])
	}
	t.Log(medians)
	if calls.Load() != 30 || medians[1]*5 > medians[0]*3 {
		t.Fatal("unexpected dispatch count or speed")
	}
}

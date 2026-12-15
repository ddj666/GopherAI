package evaluation

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
)

type Performance struct {
	Dataset   string     `json:"dataset"`
	Model     string     `json:"model"`
	Warmup    int        `json:"warmup"`
	Repeat    int        `json:"repeat"`
	Scenarios []Scenario `json:"scenarios"`
}

type Scenario struct {
	ID            string                  `json:"id"`
	Stream        bool                    `json:"stream"`
	Attempts      int                     `json:"attempts"`
	QualityPassed int                     `json:"qualityPassed"`
	Succeeded     int                     `json:"succeeded"`
	Failed        int                     `json:"failed"`
	Timeouts      int                     `json:"timeouts"`
	Stats         map[string]Distribution `json:"stats"`
}

type Distribution struct {
	Count  int      `json:"count"`
	Min    float64  `json:"min"`
	Median float64  `json:"median"`
	Max    float64  `json:"max"`
	P95    *float64 `json:"p95,omitempty"`
}

func summarize(samples []float64) Distribution {
	slices.Sort(samples)
	n := len(samples)
	d := Distribution{Count: n, Min: samples[0], Max: samples[n-1], Median: (samples[(n-1)/2] + samples[n/2]) / 2}
	if n >= 20 {
		v := samples[int(math.Ceil(.95*float64(n)))-1]
		d.P95 = &v
	}
	return d
}

func RunPerformance(ctx context.Context, db Database, warmup, repeat int, only string) (Report, error) {
	if repeat < 1 || warmup < 0 {
		return Report{}, fmt.Errorf("repeat 至少为 1，warmup 不能为负数")
	}
	all, err := Cases("all")
	if err != nil {
		return Report{}, err
	}
	cases := make([]Case, 0, 10)
	for i, source := range []string{"CHAT-03", "CHAT-03", "Q27", "MEM-01", "DOC-01", "DOC-05", "WTH-01", "WTH-02", "Q47", "retry"} {
		id := fmt.Sprintf("P%02d", i+1)
		if only != "" && only != id {
			continue
		}
		test := Case{Question: "项目框架选定了什么？", Setup: "retry", Facts: [][]string{{"React"}}, Forbidden: []string{"Vue"}}
		if source != "retry" {
			index := slices.IndexFunc(all, func(c Case) bool { return c.ID == source })
			if index < 0 {
				return Report{}, fmt.Errorf("缺少性能用例来源 %s", source)
			}
			test = all[index]
		}
		test.ID, test.Suite, test.Stream = id, "performance", id == "P02" || id == "P08"
		cases = append(cases, test)
	}
	if len(cases) == 0 {
		return Report{}, fmt.Errorf("未知性能场景 %q", only)
	}
	return run(ctx, db, cases, &Performance{Dataset: "performance-v1", Model: "deepseek-flash", Warmup: warmup, Repeat: repeat})
}

func (r *runner) measure(ctx context.Context, test Case, report *Report) error {
	plan := report.Performance
	scenario := Scenario{ID: test.ID, Stream: test.Stream, Stats: map[string]Distribution{}}
	samples := map[string][]float64{}
	defer func() {
		for key, values := range samples {
			scenario.Stats[key] = summarize(values)
		}
		plan.Scenarios = append(plan.Scenarios, scenario)
	}()
	for i := -plan.Warmup; i < plan.Repeat; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		result := r.runCase(ctx, test)
		if i < 0 {
			result.Phase = "warmup"
			result.Iteration = i + plan.Warmup + 1
			report.Results = append(report.Results, result)
			continue
		}
		result.Phase, result.Iteration = "sample", i+1
		if result.ExecutionError == "" && (result.Metrics["total_ms"] == nil || test.Stream && !hasFirstText(result.Metrics)) {
			result.ExecutionError = "缺少完整时间或流式首字指标"
		}
		report.add(result)
		scenario.Attempts++
		if result.ExecutionError != "" {
			msg := strings.ToLower(result.ExecutionError)
			if result.TimedOut || strings.Contains(msg, "deadline exceeded") || strings.Contains(msg, "timeout") || strings.Contains(msg, "超时") {
				scenario.Timeouts++
			} else {
				scenario.Failed++
			}
			continue
		}
		scenario.Succeeded++
		if len(report.Results[len(report.Results)-1].Failures) == 0 {
			scenario.QualityPassed++
		}
		for k, v := range result.Metrics {
			var n float64
			switch value := v.(type) {
			case int:
				n = float64(value)
			case int64:
				n = float64(value)
			case uint64:
				n = float64(value)
			case float64:
				n = value
			case *int64:
				if value == nil || (k == "first_text_ms" && !test.Stream) {
					continue
				}
				n = float64(*value)
			default:
				continue
			}
			samples[k] = append(samples[k], n)
		}
	}
	return nil
}

func hasFirstText(values map[string]any) bool {
	first, _ := values["first_text_ms"].(*int64)
	return first != nil
}

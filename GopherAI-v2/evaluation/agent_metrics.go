package evaluation

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
)

// Independent calls may be reordered. Only explicit prerequisites constrain them.
func agentTools(r Result) bool {
	spec := r.Agent
	seen := map[string]bool{}
	completed := map[string]bool{}
	for _, city := range r.WeatherCities {
		if !slices.Contains(spec.Cities, city) {
			return false
		}
		seen[city] = true
	}
	for _, step := range r.Answer.Steps {
		if step.Name == "get_weather" && !slices.Contains(spec.Cities, step.Input) {
			return false
		}
		for _, edge := range spec.Dependencies {
			before, after, ok := strings.Cut(edge, ">")
			if !ok || step.Name == after && !completed[before] {
				return false
			}
		}
		if step.Status == "ok" || step.Status == "completed" {
			completed[step.Name] = true
			if step.Name == "get_weather" {
				completed["city:"+step.Input] = true
			}
		}
	}
	for _, name := range r.Tools {
		if !completed[name] {
			return false
		}
	}
	for _, city := range spec.Cities {
		failed := spec.Fault != nil && spec.Fault.City == city && spec.Fault.Failures < 0
		if !seen[city] || completed["city:"+city] == failed {
			return false
		}
	}
	return true
}

// AgentBaseline retains missing observations as missing rather than zero.
type AgentBaseline struct {
	Mode    string                  `json:"mode"`
	Dataset string                  `json:"dataset"`
	Stats   map[string]Distribution `json:"stats"`
}

func agentBaseline(results []Result) *AgentBaseline {
	samples := map[string][]float64{}
	for _, r := range results {
		for _, k := range []string{"model_calls", "tool_calls", "first_text_ms", "total_ms", "input_tokens", "output_tokens"} {
			var n float64
			switch v := r.Metrics[k].(type) {
			case int:
				n = float64(v)
			case int64:
				n = float64(v)
			case uint64:
				n = float64(v)
			case float64:
				n = v
			case *int64:
				if v == nil {
					continue
				}
				n = float64(*v)
			default:
				continue
			}
			samples[k] = append(samples[k], n)
		}
	}
	b := &AgentBaseline{Mode: "baseline", Dataset: fmt.Sprintf("%x", sha256.Sum256([]byte(strings.ReplaceAll(string(agentData), "\r\n", "\n")))), Stats: map[string]Distribution{}}
	for k, values := range samples {
		b.Stats[k] = summarize(values)
	}
	return b
}

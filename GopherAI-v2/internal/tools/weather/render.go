package weather

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/location"
	"GopherAI/internal/tools/weather/intent"
	"context"
	"regexp"
	"strings"
)

func weatherLines(steps []chat.ToolStep, refs *citation.Registry) []string {
	// Only the display is collapsed. Keep all tool steps and their individual
	// source bindings for the task panel and for a later history read.
	type cityLine struct {
		index    int
		observed bool
	}
	byCity := make(map[string]cityLine)
	var lines []string
	for _, step := range steps {
		if step.Name != "get_weather" {
			continue
		}
		key := location.CityKey(step.Input)
		if key == "" {
			continue
		}
		prev, exists := byCity[key]
		obs, reason := ParseObservation(step.Input, step.Output)
		valid := step.Status == "ok" && reason == ""
		if prev.observed && !valid {
			continue
		}
		var line string
		switch {
		case valid:
			city := step.Input
			if refs.Resolve(step.SourceRef) != nil {
				city += " [" + step.SourceRef + "]"
			}
			line = city + "，当前天气为" + obs.Condition + "，气温 " + obs.Temperature + "，湿度 " + obs.Humidity + "，风速 " + obs.WindSpeed + "。"
		case step.Status == "ok":
			line = step.Input + "的天气数据不完整，暂时无法确认。"
		case step.Status == "failed":
			line = weatherFailureLine(step)
		}
		if line == "" {
			continue
		}
		if !exists {
			prev.index = len(lines)
			lines = append(lines, line)
		} else {
			lines[prev.index] = line
		}
		byCity[key] = cityLine{prev.index, valid}
	}
	return lines
}

func weatherFailureLine(step chat.ToolStep) string {
	if step.Output == ObservationFailure {
		return step.Input + "的天气站点或数据无法核实。"
	}
	code := step.ErrorCode
	if code == "" {
		switch step.Output {
		case "工具调用超时。":
			code = "timeout"
		case "工具阶段时间不足，未能开始查询。":
			code = "not_started"
		case "暂时查不到该城市的实时天气。":
			code = "unavailable"
		}
	}
	switch code {
	case "out_of_scope":
		return step.Input + "的天气来源已失效。"
	case "timeout":
		return step.Input + "天气查询超时，暂时无法确认。"
	case "not_started":
		return step.Input + "天气未能在时限内开始查询，暂时无法确认。"
	case "unavailable":
		return "暂时查不到" + step.Input + "的实时天气，请稍后重试。"
	}
	return ""
}

var weatherClaim = regexp.MustCompile(intent.MeasurementPattern)

// Keep qualitative advice, but never let it supply a second set of readings.
var qualitativeAdvice = regexp.MustCompile(`建议|推荐|适合|适宜|出行`)
var numericClaim = regexp.MustCompile(`[0-9０-９零〇一二两三四五六七八九十百千万%％°℃℉]`)

func unsafeWeatherClaim(line string) bool {
	return weatherClaim.MatchString(line) && (!qualitativeAdvice.MatchString(line) || numericClaim.MatchString(line))
}

func weatherGaps(ctx context.Context, question string, steps []chat.ToolStep, required []string) ([]string, bool) {
	seen, ok := map[string]bool{}, map[string]bool{}
	for _, s := range steps {
		if s.Name != "get_weather" || s.Input == "" {
			continue
		}
		k := location.CityKey(s.Input)
		if s.Status == "ok" {
			seen[k] = true
			if _, reason := ParseObservation(s.Input, s.Output); reason == "" {
				ok[k] = true
			}
		} else if weatherFailureLine(s) != "" {
			seen[k] = true
		}
	}
	expected := required
	if len(seen) == 0 && len(expected) == 0 {
		return nil, false
	}
	var missing []string
	for _, city := range expected {
		if k := location.CityKey(city); !seen[k] {
			missing = append(missing, city+"尚未取得天气观测。")
			seen[k] = true
		}
	}
	// Unaccounted list elements are only a warning. Never turn them into
	// cities, observations, reservations, or retry actions.
	var residual []string
	for _, item := range location.ParseWeatherTargets(tool.DirectiveText(question)).ParallelItems() {
		if !seen[location.CityKey(item)] && !strings.ContainsAny(item, "[]()<>*#`") {
			residual = append(residual, item)
		}
	}
	if len(residual) > 0 && len(seen) > 0 {
		missing = append(missing, "原问题还有并列内容未核对（"+strings.Join(residual, "、")+"），不能确认已覆盖全部要求。")
	}
	n := len(seen) - len(ok)
	metrics.From(ctx).Count(metrics.WeatherTargets, len(seen))
	metrics.From(ctx).Count(metrics.WeatherMissing, n)
	if n > 0 && len(seen) > 1 {
		missing = append(missing, "部分城市缺少有效天气数据，无法完成全部城市的比较。")
	}
	return missing, n > 0 || len(residual) > 0
}

func Present(ctx context.Context, q string, steps []chat.ToolStep, refs *citation.Registry) tool.Presentation {
	return present(ctx, q, steps, refs, nil)
}
func present(ctx context.Context, q string, steps []chat.ToolStep, refs *citation.Registry, expected []string) tool.Presentation {
	lines := weatherLines(steps, refs)
	missing, _ := weatherGaps(ctx, q, steps, expected)
	return tool.Presentation{Lines: append(lines, missing...), Instruction: "系统负责展示已验证的结果。补充说明仅给出独立解释与建议，不重写观测或推测缺失读数。", RejectClaim: func(body string) bool {
		if unsafeWeatherClaim(body) {
			return true
		}
		for _, s := range steps {
			// A target name alone is not a reading. Apply the existing
			// observation markers only to free text about that target.
			if s.Name != intent.Name || s.Input == "" || body == s.Input {
				continue
			}
			if strings.Contains(body, s.Input) && numericClaim.MatchString(body) && strings.ContainsAny(body, "%％") {
				return true
			}

		}
		return false
	}}
}

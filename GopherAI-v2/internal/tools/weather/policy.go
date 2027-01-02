package weather

import (
	"GopherAI/config"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/location"
	"encoding/json"
	"errors"
	"strings"
)

func targetsFor(q string, inputs []tool.Target, verify func(string, string) tool.Result) []tool.Target {
	if len(inputs) == 0 {
		return nil
	}
	q = tool.DirectiveText(q)
	if !Requested(q) {
		return nil
	}
	var result []tool.Target
	seen := map[string]bool{}
	add := func(target tool.Target) {
		city := target.Display
		key := location.CityKey(city)
		if city == "" || seen[key] {
			return
		}
		target.Key = key
		seen[key] = true
		result = append(result, target)
	}
	scope := location.ParseWeatherTargets(q)
	for _, v := range inputs {
		if v.Parameter != "city" {
			continue
		}
		if v.SourceRef == "" {
			if scope.Explicit(v.Display) {
				add(v)
			}
		} else if verify != nil && verify(v.Display, v.SourceRef).Status == "" {
			add(v)
		}
	}
	return result
}
func checkTask(q string, t chat.Task, a map[string]json.RawMessage) error {
	var city string
	targets := location.ParseWeatherTargets(q)
	if json.Unmarshal(a["city"], &city) != nil || targets.Rejects(city) || t.InputFrom["city"] == "" && location.CitySource(city, q, nil) == location.OriginDocument {
		return errors.New("资料地点必须绑定对应前置任务与引用。")
	}
	for _, name := range targets.ParallelItems() {
		if location.CityInText(name, strings.Join(t.RequiredFacts, " ")) && !location.SameCity(name, city) {
			return errors.New("查询目标与任务不一致。")
		}
	}
	return nil
}
func renderObservation(q string, s chat.ToolStep) string {
	if !config.AgentSettings().WeatherDirectReplyEnabled || s.Status != "ok" || s.SourceRef != "" || s.ErrorCode != "" || location.CitySource(s.Input, q, nil) != location.OriginQuestion || strings.Contains(q, "湿度") || strings.Contains(q, "风速") {
		return ""
	}
	obs, reason := ParseObservation(s.Input, strings.TrimSpace(s.Output))
	if reason != "" {
		return ""
	}
	return s.Input + "，当前天气为" + obs.Condition + "，气温 " + obs.Temperature + "，湿度 " + obs.Humidity + "，风速 " + obs.WindSpeed + "。"
}

func operationKey(q string, args map[string]any, _ []uint) string {
	city, ok := args["city"].(string)
	if !ok || city == "" {
		return ""
	}
	scope := location.ParseWeatherTargets(tool.DirectiveText(q))
	if scope.Explicit(city) && !scope.Rejects(city) {
		return location.CityKey(city)
	}
	return ""
}

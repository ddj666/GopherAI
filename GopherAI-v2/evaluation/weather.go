package evaluation

import (
	"regexp"
	"strings"
)

// 单独读取固定 MCP 原值，防止关键词通过但字段、单位或城市被改写。
var weatherMeasure = regexp.MustCompile(`[-+]?\d+(?:\.\d+)?\s*(?:°C|℃|摄氏度|%|％|km/h|公里/小时|m/s|米/秒)`)

func checkWeatherValues(result *Result) {
	if result.City == "" && result.Setup != "weather-error" {
		return
	}
	text := result.Answer.Content
	if result.Setup == "weather-error" {
		if weatherMeasure.MatchString(text) {
			result.Failures = append(result.Failures, "天气查询失败后出现观测值")
		}
		return
	}
	for _, step := range result.Answer.Steps {
		if step.Name != "get_weather" {
			continue
		}
		if step.Status == "failed" || step.Input != result.City {
			continue
		}
		fields := map[string]string{}
		for _, line := range strings.Split(step.Output, "\n") {
			key, value, ok := strings.Cut(line, ": ")
			if ok {
				fields[key] = strings.TrimSpace(value)
			}
		}
		for _, key := range []string{"温度", "湿度", "风速"} {
			label := key
			if key == "温度" {
				label = "气温"
			}
			if fields[key] == "" || !strings.Contains(text, label+" "+fields[key]) {
				result.Failures = append(result.Failures, "天气数值或单位与工具不符："+key)
			}
		}
		if len(weatherMeasure.FindAllString(text, -1)) != 3 {
			result.Failures = append(result.Failures, "天气观测值缺失或多报")
		}
		if len(result.Sources) > 0 && (step.SourceRef == "" || !strings.Contains(text, step.Input+" ["+step.SourceRef+"]")) {
			result.Failures = append(result.Failures, "地点未使用天气工具对应的资料编号")
		}
	}
}

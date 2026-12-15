package evaluation

import (
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestDetectWeatherMismatch(t *testing.T) {
	var result Result
	result.City = "杭州"
	result.Answer.Steps = []chat.ToolStep{{Name: "get_weather", Input: "杭州", Status: "ok", Output: "温度: 5.0°C\n湿度: 76%\n风速: 13.0 km/h"}}
	result.Answer.Content = "杭州，气温 5.0°C，湿度 67%，风速 13.0 km/h。"
	checkWeatherValues(&result)
	if len(result.Failures) != 1 {
		t.Fatalf("mismatch not detected: %v", result.Failures)
	}
}

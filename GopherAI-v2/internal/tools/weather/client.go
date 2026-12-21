package weather

import (
	"GopherAI/internal/agent/tool"
	"context"
	"errors"
	"log"
	"strings"
	"time"
)

func getWeather(ctx context.Context, requestID, city string, fetch func(context.Context, string) (string, error)) tool.Result {
	start := time.Now()
	text, err := fetch(ctx, city)
	log.Printf("auto chat request=%s weather_mcp_ms=%d success=%t timeout=%t canceled=%t",
		requestID, time.Since(start).Milliseconds(), err == nil && strings.TrimSpace(text) != "",
		errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled))
	if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded && err != nil {
		return tool.Result{Status: "timeout", Message: "工具调用超时。"}
	}
	if err != nil || strings.TrimSpace(text) == "" {
		return tool.Result{Status: "unavailable", Message: "暂时查不到该城市的实时天气。"}
	}
	return tool.Result{Status: "ok", Data: []string{text}}
}

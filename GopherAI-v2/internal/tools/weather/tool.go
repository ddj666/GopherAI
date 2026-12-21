package weather

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/tool"
	"context"
	"strings"

	"github.com/cloudwego/eino/schema"
)

func New(requestID string, fetch func(context.Context, string) (string, error), verify func(city, source string) tool.Result, used func(city, source string)) tool.Entry {
	return tool.Entry{
		Definition: &schema.ToolInfo{
			Name: "get_weather",
			Desc: "查指定城市实时天气。当前问题已经明确给出城市名时不传 sourceRef。仅从本轮资料提取的城市才传证明该城市用途的编号，不能仅依靠活动名称。",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"city":      {Type: schema.String, Desc: "明确的城市名，例如杭州", Required: true},
				"sourceRef": {Type: schema.String, Desc: "资料地点的原文编号，例如 D1。"},
			}),
		},
		Prepare: func(raw string) (tool.Call, tool.Result) {
			city, source, result := ParseArguments(raw)
			call := tool.Call{Key: tool.ArgumentsKey{Text: strings.ToLower(city)},
				Input: city, Progress: "正在查询" + city + "天气"}
			if result.Status != "" {
				return call, result
			}
			if result = verify(city, source); result.Status != "" {
				return call, result
			}
			call.Execute = func(ctx context.Context, _ int) tool.Result {
				defer metrics.From(ctx).Track(metrics.MCP)()
				return getWeather(ctx, requestID, city, fetch)
			}
			call.Bind = func(result tool.Result) tool.Result {
				if result.Status == "ok" && source != "" {
					result.SourceRef = source
					used(city, source)
				}
				return result
			}
			return call, tool.Result{}
		},
		Step: func(call tool.Call, result tool.Result) (string, string) {
			return call.Input, strings.Join(result.Data, "；")
		},
	}
}

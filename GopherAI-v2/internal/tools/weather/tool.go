package weather

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/location"
	"GopherAI/internal/tools/weather/intent"
	"context"
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino/schema"
)

func New(requestID string, fetch func(context.Context, string) (string, error), verify func(city, source string) tool.Result, used func(city, source string)) tool.Entry {
	return newEntry(requestID, fetch, verify, used, nil)
}
func newEntry(requestID string, fetch func(context.Context, string) (string, error), verify func(string, string) tool.Result, used func(string, string), resolve func(string) string) tool.Entry {
	var expected []string
	targets := func(q string, inputs []tool.Target) []tool.Target {
		list := targetsFor(q, inputs, verify)
		expected = []string{}
		for _, v := range list {
			expected = append(expected, v.Display)
		}
		return list
	}
	show := func(ctx context.Context, q string, steps []chat.ToolStep, refs *citation.Registry) tool.Presentation {
		return present(ctx, q, steps, refs, expected)
	}
	return tool.Entry{
		Contract:   tool.Contract{OperationKey: operationKey, SourceParameter: "sourceRef", UseFactSource: resolve != nil, TerminalTimeout: true, Targets: targets, Present: show, Direct: renderObservation, ValidateTask: checkTask, Guide: "识别用户明确要求查询天气的城市。多城时在 targets 列全问题中明确指定的城市，每个 city 分别调用一次。直接给出的城市不传 sourceRef，资料地点先绑定 text 事实，sourceRef 优先传对应 F 编号。计划用 inputFrom。", Category: tool.Live, Label: "查天气", Inputs: map[string]string{"city": "text"}},
		Definition: definition(),
		Prepare: func(raw string) (tool.Call, tool.Result) {
			city, source, result := ParseArguments(raw)
			call := tool.Call{
				Input: city, Progress: "正在查询" + city + "天气"}
			if result.Status != "" {
				return call, result
			}
			if strings.HasPrefix(source, "F") && resolve == nil {
				return call, tool.Invalid(tool.SourceNotFound, "请使用本轮有效来源。")
			}
			if result = verify(city, source); result.Status != "" {
				return call, result
			}
			// The model supplies names. Validate each declared sibling against the
			// same source policy as the actual call; never execute a sibling here.
			if source == "" {
				var scope struct{ Targets []string }
				if len(raw) > 16384 || json.Unmarshal([]byte(raw), &scope) != nil || len(scope.Targets) > 32 {
					return call, tool.Result{Status: "invalid", Message: "请核对查询目标列表。"}
				}
				for _, name := range scope.Targets {
					normalized, _, bad := validateArguments(name, "")
					if bad.Status == "" && verify(normalized, "").Status == "" {
						call.Targets = append(call.Targets, tool.Target{Display: normalized, Parameter: "city"})
					}
				}
			}
			fact := ""
			if strings.HasPrefix(source, "F") {
				fact = source
				source = resolve(fact)
				if source == "" {
					return call, tool.Invalid(tool.SourceInvalidated, "来源已失效。")
				}
			}
			call.Key = tool.ArgumentsKey{Text: location.CityKey(city)}
			call.Execute = func(ctx context.Context, _ int) tool.Result {
				defer metrics.From(ctx).Track(metrics.MCP)()
				return getWeather(ctx, requestID, city, fetch)
			}
			call.Bind = func(result tool.Result) tool.Result {
				if result.Status == "ok" && source != "" {
					result.SourceRef = source
					if fact != "" {
						result.Parents = []string{fact}
					}
					if used != nil {
						used(city, source)
					}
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

var definition = budget.StaticTool(intent.Name, "查指定城市实时天气。当前问题已经明确给出城市名时不传 sourceRef。仅从本轮资料提取的城市才传证明该城市用途的编号，不能仅依靠名称推断。", map[string]*schema.ParameterInfo{
	"city":    {Type: schema.String, Desc: "明确的城市名，例如杭州", Required: true},
	"targets": {Type: schema.Array, ElemInfo: &schema.ParameterInfo{Type: schema.String}, Desc: "用户在问题中明确要求查询的全部城市。仅声明覆盖范围，不代替单城调用。资料中的城市不填入列表。"},
	"targetEvidence": {Type: schema.Object, Desc: "可选的目标原文。直接指定或承接上轮时提供，不与 sourceRef 混用。", SubParams: map[string]*schema.ParameterInfo{
		"kind":  {Type: schema.String, Enum: []string{"question", "history"}, Required: true},
		"quote": {Type: schema.String, Desc: "含目标的本轮或前一轮用户原文", Required: true}}},
	"sourceRef": {Type: schema.String, Desc: "资料地点的事实编号 F1 或无歧义的原文编号 D1。"},
})

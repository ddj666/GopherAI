package weather

import (
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/location"
	"regexp"
	"strings"

	"github.com/cloudwego/eino/schema"
)

func VerifySource(city, source, question string, history []*schema.Message, ref *chat.Citation) tool.Result {
	targets := location.ParseWeatherTargets(question)
	if targets.Rejects(city) {
		return tool.Result{Status: "invalid", Message: "城市不符合本轮天气目标，请核对指定城市和排除条件。"}
	}
	if source != "" {
		if ref == nil || ref.ID != source || !location.CityInText(city, ref.Excerpt) {
			return tool.Result{Status: "invalid", Message: "该引用不可用或原文没有该城市。请查找能证明城市的段落。"}
		}
		if !targets.Supports(city, ref.Heading, ref.Excerpt) {
			return tool.Result{Status: "invalid", Message: "引用无法证明目标地点，请核对举办地和出发地并补查。"}
		}
		return tool.Result{}
	}
	var users []string
	for _, m := range history {
		if m != nil && m.Role == schema.User {
			users = append(users, m.Content)
		}
	}
	switch location.CitySource(city, question, users) {
	case location.OriginQuestion, location.OriginHistory:
		return tool.Result{}
	case location.OriginDocument:
		return tool.Result{Status: "invalid", Message: "请先检索资料，再提供能证明该城市角色的 sourceRef。"}
	default:
		return tool.Result{Status: "invalid", Message: "城市来源不明确，请用户确认城市。"}
	}
}

func Requested(question string) bool { return location.HasWeatherIntent(question) }

// 仅在目标明确且整句只问实时观测值时结束判断。多城市、建议和其他事项继续交给模型。
var observationOnly = regexp.MustCompile(`^(请)?(帮我)?(查询|查一下|查|告诉我|看看)?(现在|当前|实时)?@(现在|当前|实时)?的?(天气|气温|温度|湿度|风速)([和及、与](天气|气温|温度|湿度|风速))*(怎么样|如何|是多少|多少度)?[？?。！!]*$`)
var documentLocation = regexp.MustCompile(`^(先)?(从|根据)?(资料|文档)(里|中|上)?的?(查找|查询|查)?(活动)?(举办城市|举办地|所在城市|城市|地点|出发地)([，,]?再(告诉我|查一下|查)?(当地|那里|该城市))?`)

func WeatherOnly(question string) func(tool.Call, tool.Result) bool {
	q := strings.Join(strings.Fields(question), "")
	return func(call tool.Call, result tool.Result) bool {
		if call.Input == "" || strings.Contains(q, "@") {
			return false
		}
		if result.SourceRef != "" {
			return observationOnly.MatchString(documentLocation.ReplaceAllString(q, "@"))
		}
		return observationOnly.MatchString(strings.Replace(q, strings.ReplaceAll(call.Input, " ", ""), "@", 1))
	}
}

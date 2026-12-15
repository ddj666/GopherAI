package weather

import (
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/location"
	"regexp"
	"strings"

	"github.com/cloudwego/eino/schema"
)

func VerifySource(city, source, question string, history []*schema.Message, ref *chat.Citation, searched bool) tool.Result {
	if source != "" {
		if ref == nil || !location.CityInText(city, ref.Excerpt) {
			return tool.Result{Status: "invalid", Message: "该引用不可用或原文没有该城市。请查找能证明城市的段落。"}
		}
		if role := weatherLocationRole(question); role != "" && !supportsWeatherLocation(city, role, ref.Heading, ref.Excerpt) {
			return tool.Result{Status: "invalid", Message: "引用提到了该城市，但未证明它是用户要查的地点。请换用能说明该城市用途的原文。"}
		}
		return tool.Result{}
	}
	if !searched || location.CityInText(city, question) {
		return tool.Result{}
	}
	for _, message := range history {
		if message.Role == schema.User && location.CityInText(city, message.Content) {
			return tool.Result{}
		}
	}
	return tool.Result{Status: "invalid", Message: "城市来自资料时，请同时提供能证明该城市是查询地点的 sourceRef。"}
}

const weatherHostRole = "host"
const weatherDepartureRole = "departure"
const weatherMainDepartureRole = "main_departure"
const weatherBackupDepartureRole = "backup_departure"

func weatherLocationRole(text string) string {
	host := containsAny(text, "举办", "举行", "活动地点", "活动城市")
	departure := containsAny(text, "出发", "发车", "始发")
	if host == departure {
		return ""
	}
	if host {
		return weatherHostRole
	}
	main := containsAny(text, "主班车", "主要班车", "主要出发")
	backup := containsAny(text, "备选", "备用")
	if main != backup {
		if main {
			return weatherMainDepartureRole
		}
		return weatherBackupDepartureRole
	}
	return weatherDepartureRole
}

func supportsWeatherLocation(city, role, heading, excerpt string) bool {
	headingRole := weatherLocationRole(heading)
	for _, sentence := range strings.FieldsFunc(excerpt, func(r rune) bool {
		return strings.ContainsRune("。！？；;，,\n", r)
	}) {
		if !location.CityInText(city, sentence) || containsAny(sentence, "不是", "并非", "不在", "不从") {
			continue
		}
		sentenceRole := weatherLocationRole(sentence)
		if sentenceRole == role ||
			(role == weatherDepartureRole && (sentenceRole == weatherMainDepartureRole || sentenceRole == weatherBackupDepartureRole)) ||
			(headingRole == role && (sentenceRole == "" || sentenceRole == weatherDepartureRole) &&
				!containsAny(sentence, "备选", "备用", "举办", "举行")) {
			return true
		}
	}
	return false
}

func containsAny(text string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(text, term) {
			return true
		}
	}
	return false
}

// 明确要求查阅资料时，仅为同时涉及天气的提问保留天气工具。普通追问仍由模型结合历史判断。
func Requested(question string) bool {
	return containsAny(strings.ToLower(question), "天气", "气象", "气温", "温度", "几度", "湿度", "风速", "风力", "刮风", "下雨", "下雪", "降水", "降雨", "雨伞", "带伞", "穿衣", "穿什么", "冷热", "冷不冷", "热不热", "体感", "weather", "temperature", "humidity", "rain", "wind", "snow")
}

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

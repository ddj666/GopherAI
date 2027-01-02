package weather

import (
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/location"
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// NewBound keeps the public D reference while retaining the exact F parent
// for revocation. A document reference cannot bypass a prior failed binding.
func NewBound(requestID, question string, history []*schema.Message, store *evidence.Store, fetch func(context.Context, string) (string, error), used func(string, string)) tool.Entry {
	question = tool.DirectiveText(question)
	scope := location.ParseWeatherTargets(question)
	verify := func(city, source string) tool.Result {
		if source == "" {
			return VerifySource(city, source, question, history, nil)
		}
		if scope.Rejects(city) {
			return tool.Invalid(tool.PermissionDenied, "该地点不在本轮查询范围内。")
		}
		if strings.HasPrefix(source, "F") {
			f, clause, ok := store.LocalText(source)
			if !ok {
				return tool.Invalid(tool.SourceInvalidated, "请重新核对本轮的地点事实。")
			}
			if f.Kind != "text" || f.Value != city || !scope.AllowsBound(city, f.Field, clause) || !scope.AllowsBound(city, f.LiteralField(), clause) {
				return tool.Invalid(tool.PermissionDenied, "该地点不符合请求范围或已绑定的输入。")
			}
			// A registered single-clause section can supply the requested label
			// independently of a translated field. A model rename alone cannot.
			match := scope.MatchesField(city, f.Field, f.LiteralField())
			if !match && f.Field != f.LiteralField() && scope.MatchesField(city, f.Field, f.Field) {
				ref, live := store.Source(f.Source)
				match = live && strings.TrimSpace(ref.Heading) == f.Field && strings.Trim(ref.Excerpt, " \t\r\n。.!！") == strings.TrimSpace(clause) && strings.Contains(clause, f.LiteralField()) && strings.Count(clause, city) == 1
			}
			if !f.SupportsUse(question) || !match {
				return tool.Invalid(tool.AmbiguousEvidence, "请重新核对请求中的目标字段和对应的原文。")
			}
			return tool.Result{}
		}
		ref, ok := store.Source(source)
		if !ok {
			return tool.Invalid(tool.SourceNotFound, "请使用本轮检索返回的资料编号。")
		}
		for _, f := range store.Snapshot() {
			if f.Source == source && f.Kind == "text" && f.Value == city {
				return tool.Invalid(tool.AmbiguousEvidence, "请使用已核实的地点事实编号。")
			}
		}
		if len(strings.FieldsFunc(ref.Excerpt, func(r rune) bool { return strings.ContainsRune("。！？；;，,\n", r) })) > 1 && !scope.Explicit(city) {
			return tool.Invalid(tool.AmbiguousEvidence, "资料包含多个分句，请绑定准确的地点事实。")
		}
		if r := VerifySource(city, source, question, history, &ref); r.Status != "" {

			return tool.Invalid(tool.AmbiguousEvidence, "请先绑定明确的地点原文和对应字段。")
		}
		return tool.Result{}
	}
	entry := newEntry(requestID, fetch, verify, used, func(id string) string {
		f, ok := store.Get(id)
		if !ok {
			return ""
		}
		return f.Source
	})
	prepare := entry.Prepare
	entry.Prepare = func(raw string) (tool.Call, tool.Result) {
		var args struct{ TargetEvidence *struct{ Kind, Quote string } }
		if len(raw) > 16384 || json.Unmarshal([]byte(raw), &args) != nil {
			return tool.Call{}, tool.Invalid(tool.AmbiguousEvidence, "请核对目标依据。")
		}
		call, result := prepare(raw)
		if result.Status != "" || args.TargetEvidence == nil {
			return call, result
		}
		_, source, _ := ParseArguments(raw)
		proof := args.TargetEvidence
		if source != "" || !checkTarget(call.Input, proof.Kind, proof.Quote, question, history) {
			return tool.Call{}, tool.Invalid(tool.AmbiguousEvidence, "请核对目标依据与授权原文。")
		}
		return call, result
	}
	return entry
}

// A model-supplied quotation can narrow, never extend, the authorized
// source. Only the last eligible user turn can support a follow-up.
func checkTarget(city, kind, quote, q string, history []*schema.Message) bool {
	if len(quote) > 1024 || !location.CityInText(city, quote) {
		return false
	}
	if kind == "question" {
		return strings.Contains(q, quote) && location.CitySource(city, q, nil) == location.OriginQuestion
	}
	if kind != "history" {
		return false
	}
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m == nil || m.Role != schema.User {
			continue
		}
		s := strings.TrimSpace(tool.DirectiveText(m.Content))
		if s == "" || s == strings.TrimSpace(q) {
			continue
		}
		return strings.Contains(s, quote) && location.CitySource(city, q, []string{s}) == location.OriginHistory
	}
	return false
}

func VerifySource(city, source, question string, history []*schema.Message, ref *chat.Citation) tool.Result {
	targets := location.ParseWeatherTargets(question)
	if targets.Rejects(city) {
		return tool.Invalid(tool.PermissionDenied, "城市不符合本轮天气目标，请核对指定城市和排除条件。")
	}
	if source != "" {
		if ref == nil || ref.ID != source || !location.CityInText(city, ref.Excerpt) {
			return tool.Result{Status: "invalid", Message: "该引用不可用或原文没有该城市。请查找能证明城市的段落。"}
		}
		if !targets.Supports(city, ref.Heading, ref.Excerpt) {
			return tool.Result{Status: "invalid", Message: "引用无法证明目标地点，请核对本轮要求的地点并补查。"}
		}
		return tool.Result{}
	}
	var users []string
	for _, m := range history {
		if m != nil && m.Role == schema.User {
			users = append(users, tool.DirectiveText(m.Content))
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
var documentLocation = regexp.MustCompile(`^(先)?(从|根据)?(资料|文档)(里|中|上)?的?(查找|查询|查)?(?:[\p{Han}]{0,12}?)(?:城市|地点|地)([，,]?再(告诉我|查一下|查)?(当地|那里|该城市))?`)

const currentMarker = "(现在|当前|实时|目前)"

var temperatureOnly = regexp.MustCompile("^(请)?(帮我)?(查询|查一下|查|告诉我|看看)?" + currentMarker + "?@" + currentMarker + "?(多少度|的?(天气|气温|温度)(怎么样|如何|是多少|多少度)?)[？?。！!]*$")

func WeatherOnly(question string, direct bool) func(tool.Call, tool.Result) bool {
	q := tool.ObservationRequest(question)
	return func(call tool.Call, result tool.Result) bool {
		if result.Status != "ok" || result.Degraded || result.ErrorCode != "" || call.Input == "" || strings.Contains(q, "@") {
			return false
		}
		if result.SourceRef != "" {
			return observationOnly.MatchString(documentLocation.ReplaceAllString(q, "@"))
		}
		masked := strings.Replace(q, strings.ReplaceAll(call.Input, " ", ""), "@", 1)
		return observationOnly.MatchString(masked) || direct && temperatureOnly.MatchString(masked)
	}
}

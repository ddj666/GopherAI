package planner

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/location"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var ambiguous = errors.New("资料字段归属不明确。同类字段必须分别写 主体|字段 或 #序号|字段，序号从1开始且不得超过资料范围。")

type Requirement struct {
	Subject, Field string
	Ordinal        int
}

var explicitScope = regexp.MustCompile(`第.{1,3}[份个篇]|#\d|文档\d|文件\d|\.md|\.txt|《|这份|该份|各份|每份|两份|分别从|逐份|逐个|各场|分别列出`)

// Reject accidental restrictions before the plan is accepted. Never broaden
// a submitted file constraint or silently drop a requirement during execution.
func ValidateScheduleScope(tasks []chat.Task, q string, size int) error {
	if !strings.Contains(q, "签到") && !strings.Contains(q, "地铁站") {
		return nil
	}
	single := !explicitScope.MatchString(q) && len(ExtractSubjects(q)) == 0 && !strings.Contains(q, "对比") && !strings.Contains(q, "比较")
	for _, t := range tasks {
		if t.Tool != "search_document" {
			continue
		}
		for _, raw := range t.RequiredFacts {
			r, _ := ParseFactRequirement(raw)
			if single && (r.Subject == "活动地点" || r.Subject == "活动场地" || r.Subject == "会场") && !strings.Contains(q, r.Subject) {
				return errors.New("场地是字段而非活动名称，请删除虚构的场地主体。")
			}
			if size > 1 && single && r.Ordinal > 0 {
				return errors.New("用户没有限定文件，请重新提交无文件序号的资料任务，跨全部可用资料检索。")
			}
			if r.Field == "活动地点" && len(t.RequiredFacts) > 1 && !venueRequest.MatchString(q) && !strings.Contains(q, "场地") && !strings.Contains(q, "哪里") {
				return errors.New("请按用户明确询问的字段重新提交计划，不要额外要求活动地点。")
			}
		}
	}
	return nil
}

func ParseFactRequirement(s string) (Requirement, error) {
	subject, field, scoped := strings.Cut(s, "|")
	if !scoped {
		subject, field = "", s
	}
	r := Requirement{Subject: strings.TrimSpace(subject), Field: NormalizeFactField(field)}
	if r.Field == "" || strings.Contains(field, "|") || scoped && r.Subject == "" {
		return r, ambiguous
	}
	if strings.HasPrefix(r.Subject, "#") {
		n, err := strconv.Atoi(r.Subject[1:])
		if err != nil || n < 1 || strconv.Itoa(n) != r.Subject[1:] {
			return r, ambiguous
		}
		r.Ordinal = n
	}
	return r, nil
}
func ValidateFactScopes(tasks []chat.Task, size int) error {
	seen := map[string]map[string]bool{}
	for _, t := range tasks {
		if t.Tool != "search_document" {
			continue
		}
		for _, s := range t.RequiredFacts {
			r, err := ParseFactRequirement(s)
			if err != nil || r.Ordinal > size {
				return ambiguous
			}
			if r.Subject == "活动" || r.Subject == "通知" || r.Subject == "资料" {
				return errors.New("不能用活动、通知或资料作主体。未指定对象时仅填字段名如举办城市。逐个比较多个对象时用明确名称或对应文件序号。")
			}
			subjects := seen[r.Field]
			if subjects == nil {
				subjects = map[string]bool{}
				seen[r.Field] = subjects
			}
			if subjects[r.Subject] || subjects[""] || len(subjects) > 0 && r.Subject == "" {
				return ambiguous
			}
			subjects[r.Subject] = true
		}
	}
	return nil
}

func ValidateComparison(tasks []chat.Task) error {
	subjects := map[string]bool{}
	for _, t := range tasks {
		if t.Tool != "search_document" {
			continue
		}
		for _, raw := range t.RequiredFacts {
			r, err := ParseFactRequirement(raw)
			if err != nil || r.Subject == "" {
				return ambiguous
			}
			subjects[r.Subject] = true
		}
	}
	if len(subjects) == 1 {
		return ambiguous
	}
	return nil
}

// An explicit city does not depend on a document supplying other facts.
// A document-derived city must name its input, not just wait for a task.
func ValidateWeatherDependencies(tasks []chat.Task, question string, available bool) error {
	hasWeather := false
	for _, t := range tasks {
		if t.Tool != "get_weather" {
			continue
		}
		hasWeather = true
		if err := weatherInput(t, tasks, question); err != nil {
			return err
		}
	}
	if available && !hasWeather && explicitWeather.MatchString(question) && !skipWeather.MatchString(question) {
		return errors.New("用户明确要求查询实时天气，请在计划中加入各城市的 get_weather 任务。城市来自资料时注明对应的依赖和 inputFrom.city。")
	}
	return nil
}

var explicitWeather = regexp.MustCompile(`(查询|查一下|查查|查)[^。！？；]{0,40}(当前|实时|现在|今天)的?天气`)
var skipWeather = regexp.MustCompile(`(不要|不用|无需|不必|禁止|(^|[，。；！ ])别)[^。！？；]{0,40}天气`)

var missingInput = errors.New("资料天气需要先查地点。填写 dependsOn 和 inputFrom.city，例如 T1.city，并引用同一对象的城市字段。")

func weatherInput(t chat.Task, tasks []chat.Task, q string) error {
	targets := location.ParseWeatherTargets(q)
	origin := location.CitySource("", q, nil)
	subject := ""
	for _, f := range t.RequiredFacts {
		r, _ := ParseFactRequirement(f)
		if r.Subject != "" {
			subject = r.Subject
		}
		if r.Subject == "" && !LocationField(f) && !strings.ContainsAny(f, "#|") && !strings.Contains(f, "天气") && f != "气温" && f != "温度" {
			if targets.Rejects(f) {
				return errors.New("天气任务超出用户指定的城市范围。")
			}
			if targets.Explicit(f) {
				origin = location.OriginQuestion
			}
		}

	}
	if origin == location.OriginQuestion {
		if len(t.DependsOn) > 0 {
			return errors.New("已知城市请独立查天气，不要依赖其他资料字段。")
		}
		return nil
	}
	if len(t.DependsOn) == 0 && t.InputFrom["city"] == "" && origin != location.OriginDocument {
		return nil
	}
	id, ok := strings.CutSuffix(t.InputFrom["city"], ".city")
	if !ok || !slices.Contains(t.DependsOn, id) {
		return missingInput
	}
	for _, dep := range tasks {
		if dep.ID != id || dep.Tool != "search_document" {
			continue
		}
		for _, s := range dep.RequiredFacts {
			r, _ := ParseFactRequirement(s)
			if (subject == "" || r.Subject == subject) && LocationField(r.Field) {
				return nil
			}
		}
	}
	return missingInput
}
func LocationField(field string) bool {
	switch field {
	case "举办城市", "活动地点", "出发地", "出发城市", "所在城市", "主班车出发城市", "备选班车出发城市":
		return true
	}
	return false
}

var venueRequest = regexp.MustCompile(`地点|场馆|会场|地址|在哪里|在哪儿|具体位置|举办地`)

// A city lookup must not wait for a venue the user never requested.
func ScopeWeatherInputs(tasks []chat.Task, q string) {
	if !strings.Contains(q, "举办城市") || !location.HasWeatherIntent(q) || venueRequest.MatchString(q) {
		return
	}
	for _, t := range tasks {
		if t.Tool != "get_weather" {
			continue
		}
		source, ok := strings.CutSuffix(t.InputFrom["city"], ".city")
		if !ok {
			continue
		}
		for i := range tasks {
			d := &tasks[i]
			if d.ID != source || d.Tool != "search_document" {
				continue
			}
			cities := map[string]bool{}
			for _, raw := range d.RequiredFacts {
				r, _ := ParseFactRequirement(raw)
				if r.Field == "举办城市" {
					cities[r.Subject] = true
				}
			}
			d.RequiredFacts = slices.DeleteFunc(d.RequiredFacts, func(raw string) bool {
				r, _ := ParseFactRequirement(raw)
				return r.Field == "活动地点" && cities[r.Subject]
			})
		}
	}
}

package location

import (
	"regexp"
	"strings"
)

type roles uint8

const (
	host roles = 1 << iota
	departure
	mainBus
	backupBus
	buses = departure | mainBus | backupBus
)

type Targets struct {
	roles, excluded  roles
	direct, negative string
	document         bool
}

var hostWords = regexp.MustCompile(`举办|举行|活动地点|活动城市|所在城市`)
var departWords = regexp.MustCompile(`出发|发车|始发|班车`)
var mainWords = regexp.MustCompile(`主班车|主要班车|主要出发`)
var backupWords = regexp.MustCompile(`备选|备用`)

func roleOf(s string) roles {
	var r roles
	if hostWords.MatchString(s) {
		r |= host
	}
	if departWords.MatchString(s) {
		if mainWords.MatchString(s) {
			r |= mainBus
		}
		if backupWords.MatchString(s) {
			r |= backupBus
		}
		if r&buses == 0 {
			r |= departure
		}
	}
	return r
}

var denied = regexp.MustCompile(`不(?:再|要|用|必|需要)?查|无需查|禁止查|排除|^别查|不是|不要看|不要查询`)
var weatherIntent = regexp.MustCompile(`(?i)天气|气象|气温|温度|几度|湿度|风速|风力|刮风|下雨|下雪|降水|降雨|雨伞|带伞|穿衣|穿什么|冷热|冷不冷|热不热|体感|\b(?:weather|temperature|humidity|rain|wind|snow)\b`)

func HasWeatherIntent(s string) bool { return weatherIntent.MatchString(s) }

var plural = regexp.MustCompile(`两个城市|各地|各自|两地`)
var linked = regexp.MustCompile(`当地|那里|该城市|该市|那边|其天气|那个城市|这座城市`)
var limited = regexp.MustCompile(`只查|仅查|仅需|只看|只要`)

func expandRoles(r roles) roles {
	if r&departure != 0 {
		return r | buses
	}
	return r
}

var actionStart = regexp.MustCompile(`(?:并且|并|再|然后|顺便|同时|另外)\s*((?:帮我|请)?(?:只|仅|不要|别|不用|不必|无需|禁止|不再)?(?:查|看|告诉我))`)
var documentField = regexp.MustCompile(`报名|费用|收费|活动地点|活动时间|开场时间|举办城市|交通安排|参加条件|场馆`)

var queryWords = regexp.MustCompile(`请|帮我|查询|查一下|查|告诉我|看看|分别|比较|对比|今天|现在|当前|明天|实时|会不会|是否|会|怎么样|如何|是多少|的|\s+`)

// A plural modifier can describe cities already named in this clause.
// Only a bare reference may borrow targets from the previous action.
func needsPreviousWeatherTarget(clause string) bool {
	if !linked.MatchString(clause) && !plural.MatchString(clause) {
		return false
	}
	rest := linked.ReplaceAllString(clause, "")
	rest = plural.ReplaceAllString(rest, "")
	rest = weatherIntent.ReplaceAllString(rest, "")
	// Only empty connectors may remain between observations of the same target.
	return strings.Trim(queryWords.ReplaceAllString(rest, ""), "和与及、") == ""
}

// Split at the first connector after the leading field, before the other
// field's city list. Shared references keep their original antecedent.
func splitMixedFields(s string) (string, string, bool) {
	weather := weatherIntent.FindAllStringIndex(s, -1)
	field := documentField.FindStringIndex(s)
	if len(weather) == 0 || field == nil {
		return "", "", false
	}
	first, last := weather[0][0], weather[len(weather)-1][1]
	start, end := last, field[0]
	if field[1] <= first {
		start, end = field[1], first
	}
	if start >= end {
		return "", "", false
	}
	for i, c := range s[start:end] {
		if strings.ContainsRune("和与及、", c) {
			cut := start + i
			right := strings.TrimSpace(s[cut+len(string(c)):])
			return strings.TrimSpace(s[:cut]), right, true
		}
	}
	return "", "", false
}

func splitQueryActions(question string) []string {
	var actions []string
	appendPart := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if left, right, ok := splitMixedFields(s); ok {
			actions = append(actions, left, right)
			return
		}
		actions = append(actions, s)
	}
	for _, s := range strings.FieldsFunc(question, func(c rune) bool { return strings.ContainsRune("，,。；;！？\n", c) }) {
		start := 0
		for _, m := range actionStart.FindAllStringSubmatchIndex(s, -1) {
			if strings.HasSuffix(s[:m[0]], "不") {
				continue
			}
			appendPart(s[start:m[0]])
			start = m[2]
		}
		appendPart(s[start:])
	}
	return actions
}

// Only a weather clause can grant a target. The preceding clause is
// consulted for a place reference, never as an implicit second request.
func ParseWeatherTargets(q string) Targets {
	var t Targets
	prev := ""
	locked := false
	for _, s := range splitQueryActions(q) {
		before := prev
		prev = s
		r := expandRoles(roleOf(s))
		if denied.MatchString(s) {
			t.negative += " " + s
			t.excluded |= r
			continue
		}
		if locked || !HasWeatherIntent(s) {
			continue
		}
		if limited.MatchString(s) {
			t.roles = 0
			t.document = false
			t.direct = ""
			locked = true
		}
		if r != 0 {
			t.roles |= r
			continue
		}
		if documentTarget.MatchString(s) {
			t.document = true
			continue
		}
		if needsPreviousWeatherTarget(s) {
			if prior := roleOf(before); prior != 0 {
				t.roles |= expandRoles(prior)
			} else if documentTarget.MatchString(before) {
				t.document = true
			} else if multiple.MatchString(before) && !denied.MatchString(before) {
				t.direct += " " + before
			}
			continue
		}
		if !followUp.MatchString(s) {
			t.direct += " " + s
		}
	}
	return t
}
func (t Targets) Excludes(city string) bool { return CityInText(city, t.negative) }
func (t Targets) Explicit(city string) bool { return !t.Excludes(city) && CityInText(city, t.direct) }
func (t Targets) Rejects(city string) bool {
	return t.Excludes(city) || t.direct != "" && !t.Explicit(city) && t.roles == 0 && !t.document
}

var negated = regexp.MustCompile(`不是|并非|不在|不从|未在|不再|取消|未定|待定`)

func (t Targets) Supports(city, heading, excerpt string) bool {
	if t.Rejects(city) {
		return false
	}
	for _, s := range strings.FieldsFunc(excerpt, func(c rune) bool { return strings.ContainsRune("。！？；;，,\n", c) }) {
		if !CityInText(city, s) || negated.MatchString(s) {
			continue
		}
		role := roleOf(s)
		h := roleOf(heading)
		if role == 0 || role == departure && h&(mainBus|backupBus) != 0 {
			role = h
		}
		if role == 0 || role&(role-1) != 0 || role&t.excluded != 0 {
			continue
		}
		if role&t.roles != 0 || t.Explicit(city) || t.document && t.roles == 0 {
			return true
		}
	}
	return false
}

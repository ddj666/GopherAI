package location

import (
	"GopherAI/internal/domain/directive"
	"regexp"
	"slices"
	"strings"
)

type Targets struct {
	direct, negative    string
	document            bool
	selectors, excluded []string
}

// Match the user's own modifiers of a location. No dictionary of business roles.
var placeSuffix = regexp.MustCompile(`(?:所在)?(?:城市|地点|所在地|地)`)

func modifiers(q string) []string {
	var out []string
	for _, m := range placeSuffix.FindAllStringIndex(q, -1) {
		prefix := q[:m[0]]
		if i := strings.LastIndexAny(prefix, "查和与及、"); i >= 0 {
			// Do not split a multi-character verb in the middle.
			if strings.HasPrefix(prefix[i:], "查询") {
				prefix = prefix[i+len("查询"):]
			} else {
				prefix = prefix[i+3:]
			}
		}
		// Preserve the exact spelling inside a label. Removing every matching
		// character can erase the user's only selector.
		s := queryWords.ReplaceAllString(prefix, "")
		if matches := queryWords.FindAllStringIndex(prefix, -1); len(matches) > 0 {
			last := matches[len(matches)-1]
			if last[1] == len(prefix) {
				s += prefix[last[0]:]
			}
		}
		for _, k := range []string{"资料", "文件", "通知", "文档", "根据", "从", "里", "中", "再", "先"} {
			s = strings.ReplaceAll(s, k, "")
		}
		runes := []rune(s)
		if len(runes) >= 2 {
			out = append(out, s)
		}
	}
	return out
}

var denied = regexp.MustCompile(directive.NegativePrefix + `(?:查|看)|排除|不是`)
var weatherIntent = regexp.MustCompile(`(?i)天气|气象|气温|温度|几度|(?:目前|现在|当前|实时)多少度|湿度|风速|风力|刮风|下雨|下雪|降水|降雨|雨伞|带伞|穿衣|穿什么|冷热|冷不冷|热不热|体感|\b(?:weather|temperature|humidity|rain|wind|snow)\b`)

func HasWeatherIntent(s string) bool { return weatherIntent.MatchString(s) }

var plural = regexp.MustCompile(`两个城市|各地|各自|两地`)
var linked = regexp.MustCompile(`当地|那里|该城市|该市|那边|其天气|那个城市|这座城市`)
var limited = regexp.MustCompile(`只查|仅查|仅需|只看|只要`)

var actionStart = regexp.MustCompile(`(?:并且|并|再|然后|顺便|同时|另外)\s*((?:帮我|请)?(?:只|仅|不要|别|不用|不必|无需|禁止|不再)?(?:查|看|告诉我))`)

// Only a trailing citation instruction can be removed. A new city or
// another action must keep the weather clause independent.
var sourceSuffix = regexp.MustCompile(`(?:并且|并|且)(?:注明|标明|标注|附上|给出)(?:资料|原文|城市)?来源$`)
var queryWords = regexp.MustCompile(`请|帮我|查询|查一下|查|告诉我|看看|分别|比较|对比|今天|现在|当前|目前|明天|实时|会不会|是否|会|怎么样|如何|是多少|的|\s+`)

// A plural modifier can describe cities already named in this clause.
// Only a bare reference may borrow targets from the previous action.
func needsPreviousWeatherTarget(clause string) bool {
	rest := linked.ReplaceAllString(sourceSuffix.ReplaceAllString(clause, ""), "")
	rest = plural.ReplaceAllString(rest, "")
	rest = weatherIntent.ReplaceAllString(rest, "")
	// Only empty connectors may remain between observations of the same target.
	return strings.Trim(queryWords.ReplaceAllString(rest, ""), "和与及、吗呢?") == ""
}

// Split unrelated conjuncts without assuming what the other action is about.
// Shared city lists and shared weather measurements stay together.
func splitMixedFields(s string) (string, string, bool) {
	weather := weatherIntent.FindAllStringIndex(s, -1)
	if len(weather) == 0 {
		return "", "", false
	}
	first, last := weather[0][0], weather[len(weather)-1][1]
	if i := strings.IndexAny(s[last:], "和与及、"); i >= 0 {
		pos := last + i
		return s[:pos], s[pos+3:], true
	}
	for i := strings.LastIndexAny(s[:first], "和与及、"); i >= 0; i = strings.LastIndexAny(s[:i], "和与及、") {
		left, right := s[:i], s[i+3:]
		if (linked.MatchString(right) || plural.MatchString(right)) && needsPreviousWeatherTarget(right) {
			return left, right, true
		}
		if documentTarget.MatchString(left) {
			continue
		}
		words := queryWords.ReplaceAllString(left, "")
		for city := range cityAliases {
			if strings.HasSuffix(words, city) || strings.HasSuffix(words, city+"市") {
				words = ""
				break
			}
		}
		parts := multiple.Split(words, -1)
		if words != "" && len([]rune(parts[len(parts)-1])) > 3 {
			return left, right, true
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

		if denied.MatchString(s) {
			t.negative += " " + s
			t.excluded = append(t.excluded, modifiers(s)...)
			continue
		}
		if locked || !HasWeatherIntent(s) {
			continue
		}
		if limited.MatchString(s) {
			t.selectors = nil
			t.document = false
			t.direct = ""
			locked = true
		}
		if needsPreviousWeatherTarget(s) && (before != "" || linked.MatchString(s) || plural.MatchString(s)) {
			if documentTarget.MatchString(before) && !denied.MatchString(before) {
				t.document = true
				t.selectors = append(t.selectors, modifiers(before)...)
			} else if before != "" && !denied.MatchString(before) && !negated.MatchString(before) && (multiple.MatchString(before) || t.direct == "") {
				t.direct += " " + before
			}
			continue
		}
		if documentTarget.MatchString(plural.ReplaceAllString(s, "")) && !followUp.MatchString(s) {
			t.document = true
			t.selectors = append(t.selectors, modifiers(s)...)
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
	return t.Excludes(city) || t.direct != "" && !t.Explicit(city) && !t.document
}

var negated = regexp.MustCompile(`不是|并非|不在|不从|未在|不再|取消|未定|待定`)

// A confirmed binding carries the model's interpretation. Only verify the
// requested scope, the original local clause and explicit exclusions here.
func (t Targets) AllowsBound(city, field, clause string) bool {
	if t.Rejects(city) || (!t.document && !t.Explicit(city)) || !CityInText(city, clause) || negated.MatchString(clause) {
		return false
	}
	return !slices.ContainsFunc(t.excluded, func(label string) bool { return strings.Contains(field, label) || literalLabel(label, city, clause) })
}

// Compare the bound field with the user's own selectors, without deriving
// additional roles or inferring a target from the value alone.
func (t Targets) MatchesField(city, field, literal string) bool {
	if t.Explicit(city) || len(t.selectors) == 0 {
		return true
	}
	// A renamed field cannot override a different explicit source selector.
	labels := modifiers(literal)
	return slices.ContainsFunc(t.selectors, func(s string) bool {
		return strings.Contains(field, s) && (len(labels) == 0 || slices.Contains(labels, s))
	})
}

// Literal matching is only a compatibility path for older D-only calls.
// Match a complete label, including labels interrupted by a value. Never
// derive a role by taking a fixed number of characters from the question.
func literalLabel(label, city, s string) bool {
	if label == "" {
		return false
	}
	if strings.Contains(s, label) {
		return true
	}
	left, _, ok := strings.Cut(s, city)
	if !ok {
		return false
	}
	// Literal tokens of a legacy label can be separated in the source.
	rest := s
	for _, c := range label {
		_, rest, ok = strings.Cut(rest, string(c))
		if !ok {
			break
		}
	}
	if ok {
		return true
	}
	// An explicit field heading may be qualified in the question.
	if m := placeSuffix.FindStringIndex(left); m != nil && m[0] > 0 {
		field := strings.TrimSpace(left[:m[0]])
		return field != "" && strings.Contains(label, field)
	}
	return false
}

func (t Targets) Supports(city, heading, excerpt string) bool {
	for _, s := range strings.FieldsFunc(excerpt, func(c rune) bool { return strings.ContainsRune("。！？；;，,\n", c) }) {
		if !t.AllowsBound(city, "", s) {
			continue
		}
		if t.Explicit(city) || len(t.selectors) == 0 {
			return true
		}
		for _, label := range t.selectors {
			if m := placeSuffix.FindStringIndex(heading); m != nil && m[0] > 0 {
				field := heading[:m[0]]
				if strings.Contains(label, field) && strings.Contains(s, field) {
					return true
				}
			}
			if literalLabel(label, city, s) || strings.TrimSpace(s) == city && strings.Contains(heading, label) {
				return true
			}
		}
	}
	return false
}

// ParallelItems exposes residual user text for incomplete-list warnings.
// It must never authorize a target or reserve a tool slot.
var listPrefix = regexp.MustCompile("^(?:请|帮我|分别|查询|比较|对比|看看|查一下|查|只查|仅查|今天|现在|当前|实时|一下|和|与|及|、|再)+")
var listSuffix = regexp.MustCompile("(?:今天|现在|当前|实时|明天|两地|各自|各地|两个城市|的)+$")

func (t Targets) ParallelItems() []string {
	var items []string
	for _, clause := range strings.Fields(t.direct) {
		prefix := clause
		if at := weatherIntent.FindStringIndex(prefix); at != nil {
			prefix = prefix[:at[0]]
		}
		prefix = listSuffix.ReplaceAllString(listPrefix.ReplaceAllString(prefix, ""), "")
		parts := multiple.Split(prefix, 33)
		if len(parts) < 2 {
			continue
		}
		for _, part := range parts {
			if len(items) >= 32 {
				return items
			}
			if part != "" && len(part) <= 96 && t.Explicit(part) {
				items = append(items, part)
			}
		}
	}
	return items
}

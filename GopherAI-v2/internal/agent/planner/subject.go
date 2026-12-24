package planner

import (
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/domain/markdown"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Owner is derived from the source, even if no task mentions it.
type LocalFact struct {
	Text, Owner string
	Ambiguous   bool
	Section     int
}

func (p LocalFact) Matches(r Requirement) bool {
	if r.Subject == "" || strings.HasPrefix(r.Subject, "#") {
		return true
	}
	return !p.Ambiguous && p.Owner != "" && subjectName(r.Subject) == subjectName(p.Owner)
}

var suffix = regexp.MustCompile(`(分会场|场活动信息|场活动|场|站|活动安排|活动|技术交流会|交流会|通知)$`)

func subjectName(s string) string { return suffix.ReplaceAllString(s, "") }

var chapter = regexp.MustCompile(`^([一-龥]{2,8}?)(?:分会场|场活动信息|场活动|场|站|活动安排|活动|技术交流会|交流会|通知)$`)
var genericPrefix = regexp.MustCompile(`^(?:本次|活动|原|现|已|取消|不再|之前|目前|当前|具体|最新|免收|免费|此次|本场|不免|调整)`)
var declaration = regexp.MustCompile(`^([一-龥]{2,6}?)(?:场|站|分会场)\s*[:：]`)
var namedField = regexp.MustCompile(`^([一-龥]{2,6}?)(?:场|站|分会场)?(?:活动)?(?:报名费|开场时间|举办城市|活动地点|举办地点|免费报名)`)
var hostCity = regexp.MustCompile(`^(?:活动)?(?:举办城市|活动城市|举办地|活动地点位于)[：:为是 ]*([一-龥]{2,5}?)市?$`)
var combined = regexp.MustCompile(`[与和及、/，,]|汇总|对比|合集|多场|两场`)

type headingKind uint8

const (
	unknownHeading headingKind = iota
	columnHeading
	subjectHeading
	ambiguousHeading
)

type headingIdentity struct {
	kind  headingKind
	owner string
}

var shortSubject = regexp.MustCompile(`^[一-龥]{2,4}$`)
var composite = regexp.MustCompile(`^([一-龥]{2,8}?)(?:分会场|场|站)([一-龥]+)$`)

func ordinaryColumn(title string) bool {
	switch title {
	case "", "报名信息", "报名费用", "报名费", "收费标准", "活动时间", "活动地点", "交通安排", "参加条件", "注意事项", "餐饮安排", "报名须知", "费用说明", "报名方式", "报名时间", "签到时间", "开场时间", "最近地铁站":
		return true
	}
	return false
}

// A heading is a property of the document, independent of the requested cities.
func classifyHeading(title string) headingIdentity {
	title = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(title), "#"))
	if combined.MatchString(title) {
		return headingIdentity{kind: ambiguousHeading}
	}
	if ordinaryColumn(title) {
		return headingIdentity{kind: columnHeading}
	}
	if m := hostCity.FindStringSubmatch(title); m != nil {
		return headingIdentity{subjectHeading, m[1]}
	}
	if !genericPrefix.MatchString(title) {
		if m := composite.FindStringSubmatch(title); m != nil && ordinaryColumn(m[2]) {
			return headingIdentity{subjectHeading, m[1]}
		}
		if m := chapter.FindStringSubmatch(title); m != nil && !strings.Contains("活动报名交通技术交流会", m[1]) {
			return headingIdentity{subjectHeading, m[1]}
		}
		// A bare label (e.g. "上海") can only match the same subject.
		if shortSubject.MatchString(title) && !strings.ContainsAny(title, "场站") {
			return headingIdentity{subjectHeading, title}
		}
	}
	return headingIdentity{}
}

func bodyOwner(s string, set map[string]bool) (string, bool) {
	if m := hostCity.FindStringSubmatch(s); m != nil {
		return m[1], false
	}
	if m := declaration.FindStringSubmatch(s); m != nil {
		return m[1], false
	}
	if m := namedField.FindStringSubmatch(s); m != nil && !genericPrefix.MatchString(m[1]) {
		return m[1], false
	}
	if m := chapter.FindStringSubmatch(s); m != nil && !strings.Contains("活动报名交通技术交流会", m[1]) {
		return m[1], false
	}
	var found string
	for key := range set {
		name := subjectName(key)
		if name == "" || !strings.HasPrefix(s, name) {
			continue
		}
		rest := strings.TrimPrefix(s, name)
		if strings.HasPrefix(rest, "出发") || strings.HasPrefix(rest, "始发") {
			continue
		}
		if found != "" && found != name {
			return "", true
		}
		found = name
	}
	return found, false
}
func fileOwner(file string) string {
	file = strings.TrimSpace(file)
	ext := filepath.Ext(file)
	if !strings.EqualFold(ext, ".md") && !strings.EqualFold(ext, ".txt") {
		return ""
	}
	stem := strings.TrimSpace(strings.TrimSuffix(file, ext))
	if combined.MatchString(stem) || genericPrefix.MatchString(stem) {
		return ""
	}
	if shortSubject.MatchString(stem) && !chapter.MatchString(stem) {
		return ""
	}
	return classifyHeading(stem).owner
}

func pathOwner(ctx markdown.Context, fileSubject string) (string, bool) {
	for i := len(ctx.Path) - 1; i >= 0; i-- {
		if ctx.Path[i] == "" {
			continue
		}
		h := classifyHeading(ctx.Path[i])
		if h.kind != columnHeading {
			return h.owner, h.kind == ambiguousHeading
		}
	}
	return fileSubject, false
}

func LocalFacts(ref chat.Citation, set map[string]bool) []LocalFact {
	fileSubject := fileOwner(ref.FileName)
	ctx := ref.Headings
	if ctx.Current() == "" && ref.Heading != "" {
		ctx.Path[0] = ref.Heading
	}
	owner, multi := pathOwner(ctx, fileSubject)
	plain := strings.EqualFold(filepath.Ext(ref.FileName), ".txt")
	var out []LocalFact
	section := 0
	for _, paragraph := range strings.Split(strings.ReplaceAll(ref.Excerpt, "\r\n", "\n"), "\n\n") {
		section++
		for _, line := range strings.Split(paragraph, "\n") {
			if !plain {
				fenced := ctx.Fence != ""
				if ctx.Scan(line) {
					section++
					owner, multi = pathOwner(ctx, fileSubject)
					continue
				}
				if fenced || ctx.Fence != "" {
					continue
				}
			}
			for _, s := range strings.FieldsFunc(line, func(c rune) bool { return strings.ContainsRune("。；;，,！？", c) }) {
				s = strings.TrimSpace(s)
				if s == "" {
					continue
				}
				if name, amb := bodyOwner(s, set); name != "" || amb {
					owner, multi = name, amb
				}
				out = append(out, LocalFact{Text: s, Owner: owner, Ambiguous: multi, Section: section})
			}
		}
	}
	return out
}

var transportName = regexp.MustCompile(`(?:地铁|公交|火车|汽车|高铁|客运|车)(?:站.*)?$|哪一$`)
var session = regexp.MustCompile(`([一-龥]{2,6}?)(?:分会场|场|站)(?:的|活动|报名|地点|开场|费用|$)`)
var pair = regexp.MustCompile(`([一-龥]{2,5})[和与、]([一-龥]{2,5})两场`)
var boundary = regexp.MustCompile(`(?:请|帮我|核对|确认|查询|查一下|查|问|关于|比较|对比|以及|同时|分别|[与和、，。；！？ ])+`)

func ExtractSubjects(q string) []string {
	var names []string
	add := func(name string) {
		if name != "活动" && name != "几点开" && !strings.HasSuffix(name, "入") && !strings.HasSuffix(name, "开") && !strings.HasSuffix(name, "现") && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if m := pair.FindStringSubmatch(boundary.ReplaceAllStringFunc(q, func(x string) string {
		if x == "和" || x == "与" || x == "、" {
			return x
		}
		return " "
	})); m != nil {
		// The first capture can include an adjacent field ("天气和上海、南京两场").
		first := m[1]
		if i := strings.LastIndexAny(first, "和与"); i >= 0 {
			first = first[i+len("和"):]
		}
		add(first)
		add(m[2])
		return names
	}
	if strings.Contains(q, "两场") || strings.Contains(q, "各场") {
		return nil
	}
	for _, part := range boundary.Split(q, -1) {
		if m := session.FindStringSubmatch(part); m != nil {
			if !transportName.MatchString(m[1]) {
				add(m[1])
			}
		}
	}
	return names
}
func SingleSession(q string) string {
	if names := ExtractSubjects(q); len(names) == 1 {
		return names[0]
	}
	return ""
}

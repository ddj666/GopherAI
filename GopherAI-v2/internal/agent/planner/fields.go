package planner

import (
	"GopherAI/internal/domain/chat"
	"regexp"
	"slices"
	"strings"
)

// The first spelling is canonical. Short task labels do not broaden the
// admissible evidence (e.g. a transport fee is not a registration fee).
var aliases = [][]string{
	{"举办城市", "活动举办城市", "活动城市", "城市"},
	{"活动地点", "活动举办地点", "举办地点", "地点"},
	{"报名费用", "活动报名费", "报名费"},
	{"报名年龄", "报名年龄要求", "年龄要求"},
	{"开场时间", "活动开始时间", "活动开场时间", "开场时刻"},
	{"签到时间", "活动签到时间", "签到时刻", "签到", "活动签到时刻", "会议签到时间"},
	{"最近地铁站", "最近的地铁站", "活动场地最近地铁站", "活动地点最近地铁站", "活动地点最近的地铁站", "活动场馆最近地铁站", "最近地铁站名称", "活动最近地铁站", "会场最近地铁站", "最近的地铁站名称", "活动场地最近的地铁站"},
	{"报名资格", "报名条件"},
}

func NormalizeFactField(s string) string {
	s = strings.TrimSpace(s)
	switch s {
	case "费用":
		return "报名费用"
	case "年龄":
		return "报名年龄"
	}
	for _, group := range aliases {
		if slices.Contains(group, s) {
			return group[0]
		}
	}
	return s
}

var negative = regexp.MustCompile(`未提供|未说明|未确定|待定|未公布|未透露|未给出|未明确|未找到|未列出|未知|暂无|不详|另行通知|没有说明|不在|并非|不是`)

func MatchFactField(label, text string) bool {
	field := NormalizeFactField(label)
	if field == "报名费用" {
		return ResolveFee(Requirement{}, []chat.Citation{{Excerpt: text}}, nil).Value != ""
	}
	text = strings.NewReplacer(" ", "", "实际", "", "的", "").Replace(text)
	if field == "" || negative.MatchString(text) {
		return false
	}
	if strings.Contains(field, "年龄") {
		return strings.Contains(text, "岁") && (strings.Contains(text, "年满") || strings.Contains(text, "年龄") || strings.Contains(text, "周岁"))
	}
	if strings.Contains(field, "最近") && strings.Contains(field, "站") {
		return strings.Contains(text, "最近") && (strings.Contains(text, "地铁站") || field != "最近地铁站" && strings.Contains(text, "最近车站")) && strings.Count(text, "站") >= 2
	}
	if strings.Contains(field, "资格") {
		field = "报名资格"
	}
	names := []string{field}
	for _, group := range aliases {
		if group[0] == field {
			names = group
			break
		}
	}
	for _, name := range names {
		before, after, ok := strings.Cut(text, name)
		if !ok {
			continue
		}
		if field == "活动地点" && name == "地点" && strings.HasSuffix(before, "签到") {
			continue
		}
		if (field == "举办城市" || field == "活动地点") && (strings.HasSuffix(before, "出发") || strings.HasSuffix(before, "集合") || strings.HasSuffix(before, "始发")) {
			continue
		}
		if strings.Trim(after, "：:为是|-—*。") != "" {
			return true
		}
	}
	return false
}

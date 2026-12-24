package planner

import (
	"GopherAI/internal/domain/chat"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	clockToken  = regexp.MustCompile(`(上午|中午|下午|晚上|早上)?([0-9]{1,2})(?:[:：]([0-9]{2})|点(半|[0-9]{1,2}分?)?)`)
	eventLabel  = regexp.MustCompile(`签到|开场|活动开始|会议开始`)
	change      = regexp.MustCompile(`改为|调整为|变更为|更新为|更正为|改至|调整至|改到`)
	cancelEvent = regexp.MustCompile(`取消|作废|撤销|不再有效`)
	cityLabel   = regexp.MustCompile(`(?:举办城市|活动城市|举办地|^城市)(?:为|是|在|[:：]|位于)*([一-龥]{2,7}?)市?$`)
	heldIn      = regexp.MustCompile(`(?:活动|会议|交流会)在([一-龥]{2,7}?)市?(?:举办|举行)$`)
	metroLabel  = regexp.MustCompile(`最近(?:的)?地铁站(?:名称)?(?:为|是|[:：])*([一-龥a-zA-Z0-9]{1,12}?站)`)
)

func clockValue(m []string) string {
	h, _ := strconv.Atoi(m[2])
	min := 0
	if m[4] == "半" {
		min = 30
	} else {
		min, _ = strconv.Atoi(strings.TrimSuffix(m[3]+m[4], "分"))
	}
	if h >= 24 || min >= 60 || m[1] != "" && (h > 12 || h == 0) {
		return ""
	}
	switch m[1] {
	case "下午", "晚上", "中午":
		if h < 12 {
			h += 12
		}
	case "上午", "早上":
		if h == 12 {
			h = 0
		}
	}
	return fmt.Sprintf("%02d:%02d", h, min)
}

// Associate the clock with the adjacent action, never another action on the same line.
func eventValues(s, field string) []string {
	labels := eventLabel.FindAllStringIndex(s, -1)
	if len(labels) == 0 {
		return nil
	}
	var out []string
	clocks := clockToken.FindAllStringSubmatchIndex(s, -1)
	for i, idx := range clocks {
		if idx[0] > 0 && s[idx[0]-1] >= '0' && s[idx[0]-1] <= '9' {
			continue
		}
		var action string
		best := len(s) + 1
		for j, a := range labels {
			if len(clocks) == len(labels) && i != j {
				continue
			}
			var gap string
			if a[1] <= idx[0] {
				gap = s[a[1]:idx[0]]
			} else {
				gap = s[idx[1]:a[0]]
			}
			if len(gap) >= best || clockToken.MatchString(gap) || eventLabel.MatchString(gap) {
				continue
			}
			best, action = len(gap), s[a[0]:a[1]]
		}
		if action == "" || (action == "签到") != (field == "签到时间") {
			continue
		}
		if v := clockValue(clockToken.FindStringSubmatch(s[idx[0]:idx[1]])); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func scheduleValues(field, s string) []string {
	switch field {
	case "举办城市":
		for _, pattern := range []*regexp.Regexp{cityLabel, heldIn} {
			if m := pattern.FindStringSubmatch(s); m != nil && !strings.Contains(m[1], "出发") && !strings.Contains(m[1], "取消") {
				return []string{m[1]}
			}
		}
	case "最近地铁站":
		if m := metroLabel.FindStringSubmatch(s); m != nil {
			return []string{m[1]}
		}
	default:
		return eventValues(s, field)
	}
	return nil
}

// ResolveSchedule receives already authorized, ordinal-filtered references.
// Explicit corrections supersede originals independent of worker completion order.
func ResolveSchedule(r Requirement, refs []chat.Citation, set map[string]bool) (FactEvidence, bool) {
	f := FactEvidence{Requirement: r, Status: Missing}
	switch r.Field {
	case "举办城市", "签到时间", "开场时间", "最近地铁站":
	default:
		return f, false
	}
	type candidate struct {
		value, text string
		ref         chat.Citation
	}
	var base, updates, removed []candidate
	for _, ref := range refs {
		for _, part := range LocalFacts(ref, set) {
			if !part.Matches(r) {
				continue
			}
			s := strings.Join(strings.Fields(part.Text), "")
			if strings.HasPrefix(s, "活动于") && strings.HasSuffix(s, "开始") {
				s = strings.TrimSuffix(s, "开始") + "开场"
			}
			if NormalizeFactField(ref.Heading) == r.Field && !strings.Contains(s, r.Field) {
				s = r.Field + "：" + s
			}
			if negative.MatchString(s) {
				continue
			}
			c := candidate{text: part.Text, ref: ref}
			if loc := change.FindStringIndex(s); loc != nil {
				prefix := eventLabel.FindString(s[:loc[0]])
				if prefix == "" && strings.Contains(s[:loc[0]], r.Field) {
					prefix = r.Field
				}
				s = prefix + s[loc[1]:]
				for _, v := range scheduleValues(r.Field, s) {
					c.value = v
					updates = append(updates, c)
				}
				continue
			}
			if cancelEvent.MatchString(s) {
				if strings.Contains(s, strings.TrimSuffix(r.Field, "时间")) {
					removed = append(removed, c)
				}
				continue
			}
			for _, v := range scheduleValues(r.Field, s) {
				c.value = v
				base = append(base, c)
			}
		}
	}
	if len(updates) > 0 {
		base = updates
	} else if len(removed) > 0 {
		f.Status = Withdrawn
		f.Text = removed[0].text
		f.Sources = []chat.Citation{removed[0].ref}
		return f, true
	}
	for _, c := range base {
		if f.Status == Missing {
			f.Text = c.text
			f.Status = Confirmed
			f.Value = c.value
		} else if c.value != f.Value {
			f.Status = Conflict
			f.Value = ""
		}
		if !slices.Contains(f.Sources, c.ref) {
			f.Sources = append(f.Sources, c.ref)
		}
	}
	return f, true
}

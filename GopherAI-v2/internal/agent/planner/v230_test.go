package planner

import (
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestV230Schedule(t *testing.T) {
	for _, c := range []struct {
		id, subject, field, body, want string
		status                         FactStatus
	}{
		{"IC01", "", "举办城市", "举办城市为杭州", "杭州", Confirmed},
		{"IC01-city", "", "举办城市", "活动在杭州市举行", "杭州", Confirmed},
		{"IC02", "", "活动签到时间", "9 月 18 日 09:00 签到", "09:00", Confirmed},
		{"IC02-day", "", "签到时间", "上午9点签到", "09:00", Confirmed},
		{"IC02-invalid", "", "签到时间", "签到时间25:70", "", Missing},
		{"IC03-start", "", "开场时间", "活动于 14:30 开始", "14:30", Confirmed},
		{"IC03", "", "开场时间", "09:00签到09:30开场", "09:30", Confirmed},
		{"IC03-checkin", "", "签到时间", "09:00 签到，09:30 开场", "09:00", Confirmed},
		{"IC04", "", "活动场地最近地铁站", "最近地铁站为凤起路站", "凤起路站", Confirmed},
		{"IC06", "", "签到时间", "签到待定，09:30 开场", "", Missing},
		{"IC07", "", "签到时间", "签到时间09:00。签到时间09:15", "", Conflict},
		{"IC08", "", "签到时间", "09:00签到。签到时间已撤销", "", Withdrawn},
		{"IC08-update", "", "签到时间", "签到改为下午2点半。09:00签到", "14:30", Confirmed},
		{"IC09", "", "举办城市", "主班车出发地为上海。举办城市：杭州市", "杭州", Confirmed},
		{"IC09-origin", "", "举办城市", "出发城市为上海", "", Missing},
		{"IC10", "杭州", "签到时间", "## 上海场\n签到时间08:00。\n## 杭州场\n签到时间09:00。", "09:00", Confirmed},
	} {
		t.Run(c.id, func(t *testing.T) {
			ref := chat.Citation{ID: "D1", DocumentID: 17, Excerpt: c.body}
			f, ok := ResolveSchedule(Requirement{Subject: c.subject, Field: NormalizeFactField(c.field)}, []chat.Citation{ref}, nil)
			if !ok || f.Status != c.status || f.Value != c.want || c.status != Missing && (len(f.Sources) != 1 || f.Sources[0] != ref || f.Text == "") {
				t.Fatal(f)
			}
		})
	}
}

func TestV230TransitQuestion(t *testing.T) {
	for _, q := range []string{"最近地铁站是哪一站", "根据资料，几点签到，最近地铁站是哪一站？请分别引用两份资料。", "最近的地铁站", "最近公交站"} {
		if subject := SingleSession(q); subject != "" {
			t.Fatal(q, subject)
		}
	}
	if SingleSession("查杭州站的活动安排") != "杭州" {
		t.Fatal("lost event subject")
	}
}

func TestV230UnrequestedScopes(t *testing.T) {
	for _, c := range []struct {
		q      string
		fields []string
		bad    bool
	}{
		{"核对签到时间和最近地铁站", []string{"活动地点|最近地铁站"}, true},
		{"核对签到时间和最近地铁站", []string{"#1|签到时间"}, true},
		{"核对签到时间和最近地铁站", []string{"最近地铁站", "活动地点"}, true},
		{"第一份文件的签到时间", []string{"#1|签到时间"}, false},
		{"核对签到时间和活动地点", []string{"签到时间", "活动地点"}, false},
	} {
		if err := ValidateScheduleScope([]chat.Task{{Tool: "search_document", RequiredFacts: c.fields}}, c.q, 2); (err != nil) != c.bad {
			t.Fatal(c, err)
		}
	}
}

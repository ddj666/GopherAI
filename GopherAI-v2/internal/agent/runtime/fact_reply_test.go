package runtime

import (
	"GopherAI/internal/agent/loop"
	"GopherAI/internal/domain/chat"
	"strings"
	"testing"
)

func TestV231ScheduleComparison(t *testing.T) {
	const q = "请对比两份通知的签到时间是否一致，分别引用甲通知和乙通知的原文。"
	first := chat.Citation{DocumentID: 1, ID: "D1", FileName: "甲通知.md", Excerpt: "星桥研讨会签到时间为上午09:00。"}
	second := first
	second.DocumentID, second.ID, second.FileName = 2, "D2", "乙通知.md"
	different, duplicate, other := second, second, second
	different.Excerpt = "星桥研讨会签到时间为上午10:00。"
	duplicate.DocumentID, duplicate.FileName = first.DocumentID, first.FileName
	other.Excerpt = "星桥研讨会开场时间为上午09:00。"
	for _, tc := range []struct {
		name, question string
		ref            chat.Citation
		want, avoid    string
	}{
		{"same", q, second, "签到时间一致，均为09:00[D1][D2]", "冲突"},
		{"conflict", q, different, "冲突", "均为"},
		{"one document twice", q, duplicate, "无法确认两份资料是否一致", "均为"},
		{"other field", q, other, "无法确认两份资料是否一致", "均为"},
		{"ordinary", "请查签到时间", second, "签到时间为09:00", "一致"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := loop.DocumentFacts(tc.question, []chat.Citation{first, tc.ref})
			answer := strings.Join(scheduleAnswer(tc.question, facts, []uint{1, 2}).lines, "\n")
			if !strings.Contains(answer, tc.want) || strings.Contains(answer, tc.avoid) {
				t.Fatal(answer)
			}
		})
	}
}

func TestV231CheckinPlaceDoesNotConfirmVenue(t *testing.T) {
	const q = "两份文件写的星桥研讨会签到地点分别是什么？到底该去哪里？请逐项引用。"
	a := chat.Citation{ID: "D1", DocumentID: 1, Excerpt: "星桥研讨会签到地点为松涛厅。"}
	b := chat.Citation{ID: "D2", DocumentID: 2, Excerpt: "星桥研讨会签到地点为云杉厅。"}
	for _, refs := range [][]chat.Citation{{a, b}, {b, a}} {
		if f, ok := loop.DocumentFacts(q, refs).Find("活动地点"); ok {
			t.Errorf("unasked venue hint: %v %s", f.Status, f.Value)
		}
	}
	c := chat.Citation{ID: "D3", DocumentID: 1, Excerpt: "活动地点为星桥会展中心。"}
	f, ok := loop.DocumentFacts("签到地点和活动地点分别是什么？", []chat.Citation{a, c}).Find("活动地点")
	if !ok || len(f.Sources) != 1 || f.Sources[0].ID != c.ID {
		t.Errorf("wrong venue evidence: %+v", f)
	}
}

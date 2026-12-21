package planner

import (
	"GopherAI/internal/domain/chat"
	"slices"
	"testing"
)

func TestV224_02(t *testing.T) {
	if SingleSession("请查上海场的报名费和开场时间。") != "上海" {
		t.Fatal("lost owner")
	}
}
func TestV224_11(t *testing.T) {
	for q, w := range map[string]string{"查上海场报名费": "上海", "上海场的开场时间": "上海", "杭州场活动地点和场馆名称": "杭州", "上海场的报名费以及上海场开场时间": "上海", "活动几点开场": "", "查活动场馆和开场时间": ""} {
		if SingleSession(q) != w {
			t.Fatal(q, ExtractSubjects(q))
		}
	}
	for _, q := range []string{"上海场和杭州场报名费", "比较上海和杭州两场活动"} {
		if !slices.Equal(ExtractSubjects(q), []string{"上海", "杭州"}) {
			t.Fatal(q, ExtractSubjects(q))
		}
	}
}
func TestV224_15(t *testing.T) {
	for _, label := range []string{"上海场：", "上海站: ", "上海分会场：", "上海场，", "上海场\n"} {
		f := LocalFacts(chat.Citation{Heading: "杭州场", Excerpt: label + "报名费80元"}, nil)
		if f[len(f)-1].Owner != "上海" {
			t.Fatal(f)
		}
	}
}

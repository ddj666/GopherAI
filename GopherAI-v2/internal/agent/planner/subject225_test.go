package planner

import (
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestFileOwner(t *testing.T) {
	for file, want := range map[string]string{"上海活动.md": "上海", "杭州活动.MD": "杭州", "上海场.md": "上海", "杭州站.txt": "杭州", "上海活动安排.md": "上海", "杭州与上海活动汇总.md": "", "多场活动合集.md": "", "活动通知.md": "", "上海活动.pdf": ""} {
		if got := fileOwner(file); got != want {
			t.Error(file, got)
		}
	}
}
func TestNeutralHeadingFallback(t *testing.T) {
	for _, h := range []string{"报名信息", "报名费用", "收费标准", "活动时间", "活动地点", "交通安排", "参加条件", "注意事项"} {
		facts := LocalFacts(chat.Citation{FileName: "上海活动.md", Heading: h, Excerpt: "报名费80元。\n## " + h + "\n报名费80元。"}, nil)
		if len(facts) != 2 || facts[0].Owner != "上海" || facts[1].Owner != "上海" {
			t.Error(h, facts)
		}
	}
}
func TestExplicitHeadingOverride(t *testing.T) {
	facts := LocalFacts(chat.Citation{FileName: "上海活动.md", Heading: "杭州场", Excerpt: "报名费65元。\n## 上海站\n报名费80元。\n南京场：报名费50元。"}, nil)
	if len(facts) != 3 || facts[0].Owner != "杭州" || facts[1].Owner != "上海" || facts[2].Owner != "南京" {
		t.Error(facts)
	}
}
func TestAmbiguousHeading(t *testing.T) {
	for _, h := range []string{"上海与杭州活动", "两场活动汇总", "上海、杭州报名费用", "上海,杭州报名费用"} {
		facts := LocalFacts(chat.Citation{FileName: "上海活动.md", Excerpt: "## " + h + "\n报名费80元。"}, map[string]bool{"上海": true})
		if len(facts) != 1 || !facts[0].Ambiguous || facts[0].Owner != "" {
			t.Error(h, facts)
		}
	}
}
func TestHeadingFeeBoundary(t *testing.T) {
	facts := LocalFacts(chat.Citation{FileName: "上海活动.md", Excerpt: "## 报名信息\n报名费80元。\n## 餐饮安排\n调整为65元。"}, nil)
	if len(facts) != 2 || facts[0].Section == facts[1].Section {
		t.Error(facts)
	}
}

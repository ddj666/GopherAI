package planner

import (
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestV226_10(t *testing.T) {
	for _, parent := range []string{"杭州场", "杭州与上海"} {
		ref := chat.Citation{FileName: "上海活动.md", Excerpt: "## " + parent + "\n### 报名信息\n报名费65元。\n## 上海场\n### 报名信息\n报名费80元。\n南京场：报名费50元。"}
		facts := LocalFacts(ref, nil)
		if len(facts) != 3 || facts[0].Ambiguous != (parent == "杭州与上海") || parent == "杭州场" && facts[0].Owner != "杭州" || facts[1].Owner != "上海" || facts[2].Owner != "南京" {
			t.Fatal(facts)
		}
	}
}
func TestV226_13(t *testing.T) {
	c := chat.Citation{FileName: "上海场.md", Excerpt: "## 杭州场\n### 报名信息\n报名费65元。\n### 餐饮安排\n调整为80元。"}
	f := ResolveFee(Requirement{Subject: "杭州", Field: "报名费用"}, []chat.Citation{c}, nil)
	if f.Value != "65元" {
		t.Fatal(f)
	}
}

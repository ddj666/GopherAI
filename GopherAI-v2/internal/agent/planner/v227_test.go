package planner

import (
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestV227_04(t *testing.T) {
	ref := chat.Citation{FileName: "上海活动.md", Heading: "杭州场报名信息", Excerpt: "报名费：65元。"}
	ref.Headings.Path = [6]string{"上海活动", ref.Heading}
	for _, set := range []map[string]bool{nil, {"上海": true}, {"杭州": true}, {"上海": true, "杭州": true}} {
		f := LocalFacts(ref, set)
		if len(f) != 1 || f[0].Owner != "杭州" || f[0].Ambiguous {
			t.Fatal(set, f)
		}
	}
}
func TestV227_05(t *testing.T) {
	for title, city := range map[string]string{"上海场报名费用": "上海", "杭州站收费标准": "杭州", "南京分会场活动地点": "南京", "北京场交通安排": "北京", "杭州场活动时间": "杭州"} {
		if got := classifyHeading(title); got.kind != subjectHeading || got.owner != city {
			t.Error(title, got)
		}
	}
}
func TestV227_06(t *testing.T) {
	for title, city := range map[string]string{"报名信息": "上海", "上海与杭州报名费用": "", "杭州场内部备注": "", "本场报名信息": "", "活动报名信息": "", "杭州场报名费用附录": ""} {
		ref := chat.Citation{FileName: "上海活动.md", Excerpt: "# 上海活动\n## " + title + "\n### 收费标准\n报名费65元。\n南京场报名费80元。"}
		f := LocalFacts(ref, map[string]bool{"杭州": true})
		if len(f) != 2 || f[0].Owner != city || f[1].Owner != "南京" {
			t.Error(title, f)
		}
	}
}

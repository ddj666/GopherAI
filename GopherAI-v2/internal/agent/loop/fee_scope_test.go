package loop

import (
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestDualCityFeeSnapshot(t *testing.T) {
	for _, q := range []string{"请查询上海、南京两场报名费和杭州、北京两地的天气。", "只查杭州天气和上海、南京两场的报名费。"} {
		p := planning{question: q, documents: []uint{1}, candidates: []chat.Citation{{ID: "D1", DocumentID: 1, Heading: "上海场", Excerpt: "报名费65元。"}, {ID: "D2", DocumentID: 1, Heading: "南京场", Excerpt: "报名费80元。"}}}
		p.refreshFacts()
		for _, tc := range []struct{ city, fee, id string }{{"上海", "65元", "D1"}, {"南京", "80元", "D2"}} {
			f := p.facts.fields[factKey{req: planner.Requirement{Subject: tc.city, Field: "报名费用"}}]
			if f.Status != planner.Confirmed || f.Value != tc.fee || len(f.Sources) != 1 || f.Sources[0].ID != tc.id {
				t.Fatal(q, p.facts.hint())
			}
		}
	}
}

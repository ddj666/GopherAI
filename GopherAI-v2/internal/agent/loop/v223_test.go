package loop

import (
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/domain/chat"
	"testing"
)

func singleTarget(name string) *planning {
	a := venueFixture("杭州与上海活动汇总.md")
	a.Excerpt += "报名费：65元。"
	return observeDocs(name+"|活动地点", name+"|报名费", a)
}
func TestV223_01(t *testing.T) {
	p := singleTarget("上海")
	if len(p.evidence["A"])+len(p.evidence["B"]) != 0 {
		t.Fatal(p.current)
	}
}
func TestV223_02(t *testing.T) {
	p := singleTarget("杭州")
	if len(p.evidence["A"])+len(p.evidence["B"]) != 2 {
		t.Fatal(p.current)
	}
}
func TestV223_03(t *testing.T) { checkVenue(t, "杭州与上海活动汇总.md") }
func TestV223_04(t *testing.T) {
	a := venueFixture("杭州与上海活动汇总.md")
	b := a
	b.ID = "D2"
	b.Heading = "上海分会场"
	b.Excerpt = "活动地点：会展中心"
	p := observeDocs("上海|地点", "杭州|地点", a, b)
	if p.evidence["A"]["上海|地点"].ref.ID != "D2" || p.evidence["B"]["杭州|地点"].ref.ID != "D1" {
		t.Fatal(p.current)
	}
}
func TestV223_05(t *testing.T) {
	a := venueFixture("上海活动.md")
	a.Excerpt = "杭州场报名费为65元。上海场报名费为80元。"
	p := observeDocs("杭州|报名费", "上海|报名费", a)
	if p.evidence["A"]["杭州|报名费"].text != "杭州场报名费为65元" || p.evidence["B"]["上海|报名费"].text != "上海场报名费为80元" {
		t.Fatal(p.current)
	}
}
func TestV223_06(t *testing.T) {
	p := planning{question: "请查上海场的活动地点和报名费用"}
	r := p.scoped(planner.Requirement{Subject: "#1", Ordinal: 1, Field: "活动地点"})
	if matchFactEvidence(r, venueFixture("上海活动.md"), []uint{105}, nil) != "" {
		t.Fatal("ordinal ignored scope")
	}
	for _, a := range []chat.Citation{
		{ID: "D1", DocumentID: 105, Heading: "杭州站", FileName: "上海活动.md", Excerpt: "活动地点：会展中心"},
		{ID: "D1", DocumentID: 105, FileName: "杭州与上海活动汇总.md", Excerpt: "活动地点：会展中心"},
		{ID: "D1", DocumentID: 105, FileName: "上海活动.md", Excerpt: "举办城市：杭州。活动地点：会展中心"}} {
		p := observeDocs("上海|地点", "时间", a)
		if len(p.evidence["A"]) != 0 {
			t.Fatal(a)
		}
		p.current.Tasks[0].Status = "completed"
		p.evidence["A"]["上海|地点"] = factEvidence{subject: "上海", text: "活动地点：会展中心", ref: a}
		if p.transferable(p.current).Tasks[0].Status == "completed" {
			t.Fatal("stale evidence")
		}
	}
}

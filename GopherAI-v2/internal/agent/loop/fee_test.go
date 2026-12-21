package loop

import (
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/domain/chat"
	"strings"
	"testing"
)

func feeCheck(t *testing.T, want string, samples ...string) {
	t.Helper()
	for _, s := range samples {
		ref := chat.Citation{ID: "D1", DocumentID: 105, Excerpt: s}
		fee := planner.ResolveFee(planner.Requirement{}, []chat.Citation{ref}, nil)
		p := observeDocs("报名费用", "开场时间", ref)
		if fee.Value != want || (p.current.Tasks[0].Status == "completed") != (want != "") {
			t.Errorf("%s: got %q want %q", s, fee.Value, want)
		}
	}
}
func TestV223_14(t *testing.T) {
	feeCheck(t, "免费", "免费报名", "免收报名费", "原收费80元，现改为免费报名")
	feeCheck(t, "0元", "报名费用为0元")
}
func TestV223_15(t *testing.T) {
	feeCheck(t, "", "本次活动不再免费报名，具体金额另行通知", "已取消免费报名政策", "本次活动不免报名费", "原报名费用已经失效", "免费报名已取消，具体费用另行通知", "原报名费65元，现已取消，后续另行通知")
	p := observeDocs("报名费", "开场时间", chat.Citation{ID: "D1", DocumentID: 105, Excerpt: "取消免费报名，开场时间：14:30。"})
	if p.current.Tasks[1].Status != "completed" || !strings.Contains(p.hint(), "缺失：报名费") {
		t.Fatal(p.hint())
	}
}
func TestV223_16(t *testing.T) {
	feeCheck(t, "65元", "原免费报名，现改为收费65元", "原免费报名，现报名费为65元")
}
func TestV223_17(t *testing.T) {
	feeCheck(t, "80元", "原报名费65元，现调整为80元")
	a := chat.Citation{ID: "D1", DocumentID: 105, Excerpt: "报名费65元"}
	b := chat.Citation{ID: "D2", DocumentID: 208, Excerpt: "报名费现已调整为80元"}
	for _, refs := range [][]chat.Citation{{a, b}, {b, a}} {
		p := observeDocs("报名费", "地点", refs...)
		if p.evidence["A"]["报名费"].ref.ID != "D2" {
			t.Fatal(p.current)
		}
	}
}
func TestV223_18(t *testing.T) {
	feeCheck(t, "", "杭州报名费65元。上海报名费现调整为80元")
	feeCheck(t, "", "报名费65元。报名费80元。", "报名费65元和80元", "报名费65元已失效")
	a := chat.Citation{ID: "D1", DocumentID: 105, Excerpt: "杭州报名费65元"}
	b := chat.Citation{ID: "D2", DocumentID: 208, Excerpt: "杭州报名费80元"}
	p := observeDocs("杭州|报名费", "上海|报名费", a, b)
	if len(p.evidence["A"])+len(p.evidence["B"]) > 0 {
		t.Fatal(p.current)
	}
}

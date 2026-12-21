package planner

import (
	"GopherAI/internal/domain/chat"
	"testing"
)

func price(t *testing.T, name, s, want string) {
	t.Helper()
	f := ResolveFee(Requirement{Subject: name}, []chat.Citation{{Excerpt: s}}, nil)
	if f.Value != want || want == "" && !f.Withdrawn {
		t.Fatalf("%s: %+v", s, f)
	}
}
func TestV224_01(t *testing.T) {
	price(t, "杭州", "杭州场报名费65元。上海场：报名费调整为80元。", "65元")
}
func TestV224_03(t *testing.T) { price(t, "", "报名费65元。餐费调整为80元。", "65元") }
func TestV224_04(t *testing.T) {
	price(t, "", "报名费已调整为80元。该报名费标准已作废，具体金额另行通知。", "")
}
func TestV224_08(t *testing.T) {
	price(t, "上海", "杭州场报名费65元。上海场报名费调整为80元。", "80元")
}
func TestV224_09(t *testing.T) { price(t, "", "原报名费65元，现调整为80元。", "80元") }
func TestV224_17(t *testing.T) {
	price(t, "", "报名费调整为80元，该标准已作废，现报名费90元。", "90元")
}
func TestV224_18(t *testing.T) {
	price(t, "", "报名费65元。保险费调整为30元，现改为80元。交通费90元。", "65元")
	price(t, "杭州", "杭州报名费65元。上海场：调整为80元。", "65元")
}

func TestPriceContextBoundary(t *testing.T) {
	price(t, "", "报名费65元。\n\n现调整为80元。", "65元")
	price(t, "", "报名费65元。\n## 交通\n现调整为80元。", "65元")
}

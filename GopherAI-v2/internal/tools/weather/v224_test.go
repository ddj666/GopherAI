package weather

import (
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestV224_12(t *testing.T) {
	q := "只查杭州天气，顺便查上海报名费"
	if VerifySource("上海", "D1", q, nil, &chat.Citation{ID: "D1", Excerpt: "举办城市上海"}).Status != "invalid" || VerifySource("杭州", "", q, nil, nil).Status != "" {
		t.Fatal(q)
	}
}
func TestV224_21(t *testing.T) {
	TestV222E12(t)
	if VerifySource("上海", "D1", "查举办地天气，不要查上海", nil, &chat.Citation{ID: "D1", Excerpt: "举办城市上海"}).Status != "invalid" {
		t.Fatal("excluded target")
	}
}

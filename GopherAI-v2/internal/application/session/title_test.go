package session

import "testing"

func TestDeriveTitle(t *testing.T) {
	cases := []struct {
		question string
		want     string
	}{
		{"请写一篇约 1200 字的说明文，主题是城市骑行安全，分三部分展开，语言平实。", "城市骑行安全"},
		{"请写一篇约 1200 字的说明文，主题是家庭节水，分两部分展开，语言平实。", "家庭节水"},
		{"请写一篇约 1200 字的说明文，主题是社区垃圾分类，分两部分展开。", "社区垃圾分类"},
		{"资料里说活动城市是哪里？", "资料里说活动城市是哪里"},
		{"", "新会话"},
	}
	for _, tc := range cases {
		if got := DeriveTitle(tc.question); got != tc.want {
			t.Fatalf("DeriveTitle(%q) = %q, want %q", tc.question, got, tc.want)
		}
	}
}

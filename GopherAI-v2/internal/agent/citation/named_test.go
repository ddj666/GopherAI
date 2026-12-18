package citation

import (
	"GopherAI/internal/domain/chat"
	"strings"
	"testing"
)

func TestNamedMarkerMatchesOnlyAllowedSource(t *testing.T) {
	d := New([]uint{1})
	d.Add(chat.Citation{DocumentID: 1, FileName: "会场指南.md"})
	d.Add(chat.Citation{DocumentID: 2, FileName: "其他.md"})
	for _, tc := range []struct {
		raw, want string
		count     int
	}{
		{"杭州[来源：D1]。", "杭州[D1]。", 1},
		{"【 来源 : D1 】[来源：D2][来源:D99]", "[D1]", 1},
		{"[来源：D1][D1]", "[D1][D1]", 1},
		{"[来源：资料库]", "[来源：资料库]", 0},
		{"备注[来源", "备注[来源", 0},
		{"地点[来源：D1", "地点", 0},
		{"地点〔D1〕，日期〔D9〕。", "地点[D1]，日期。", 1},
		{"散场[会场指南.md D1]。", "散场[D1]。", 1},
		{"[其他.md D1]", "[其他.md D1]", 0},
		{"[其他.md D2]", "[其他.md D2]", 0},
		{"前文[会场指南.md", "前文[会场指南.md", 0},
		{"[D1]和[会场指南.md D1]", "[D1]和[D1]", 1},
	} {
		text, _ := d.Clean(DiscardIncomplete(tc.raw))
		var out strings.Builder
		stream := d.Stream(func(s string) error { out.WriteString(s); return nil })
		for _, ch := range tc.raw {
			if err := stream.Push(string(ch)); err != nil {
				t.Fatal(err)
			}
		}
		if err := stream.Flush(); err != nil {
			t.Fatal(err)
		}
		if text != tc.want || out.String() != text || len(d.Sources(text)) != tc.count {
			t.Errorf("raw=%q text=%q stream=%q", tc.raw, text, out.String())
		}
	}
}

package loop

import (
	"GopherAI/internal/domain/chat"
	"strings"
	"testing"
)

func TestHeadingToolCopy(t *testing.T) {
	c := chat.Citation{ID: "D1", Heading: "报名信息", Excerpt: strings.Repeat("正文", 500)}
	c.Headings.Path[1] = "杭州场"
	c.Headings.Path[2] = c.Heading
	r := toolResult{Documents: []chat.Citation{c}}
	for _, payload := range []string{toolPayload(r), compactedPayload(r)} {
		if !strings.Contains(payload, "杭州场 / 报名信息") || r.Documents[0] != c {
			t.Fatal("lost path or mutated evidence")
		}
	}
}

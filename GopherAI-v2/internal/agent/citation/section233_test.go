package citation

import (
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestV233SectionKey(t *testing.T) {
	r := New([]uint{4})
	c := chat.Citation{DocumentID: 4, SectionID: 1, StartLine: 1, EndLine: 1, Excerpt: "same"}
	if r.Add(c).ID != "D1" || r.Add(c).ID != "D1" {
		t.Fatal("duplicate")
	}
	c.SectionID = 2
	if r.Add(c).ID != "D2" {
		t.Fatal("merged different sections")
	}
	c.SectionID = 0
	if r.Add(c).ID != "D3" || r.Add(c).ID != "D3" {
		t.Fatal("legacy")
	}
}

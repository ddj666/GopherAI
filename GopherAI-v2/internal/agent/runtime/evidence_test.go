package runtime

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/domain/chat"
	"testing"
)

func TestMissingPhone(t *testing.T) {
	refs := citation.New([]uint{1})
	refs.Add(chat.Citation{DocumentID: 1, Excerpt: "签到地点为松涛厅。"})
	steps := []chat.ToolStep{{Name: "search_document", Status: "ok"}}
	q := "根据资料，星桥研讨会的机场接送电话是多少？"
	if !missingPhone(q, steps, refs) || missingPhone("签到地点和接送电话是多少？", steps, refs) {
		t.Fatal("unexpected phone scope")
	}
	steps[0].Status = "failed"
	if missingPhone(q, steps, refs) {
		t.Fatal("failed lookup")
	}
	steps[0].Status = "ok"
	refs.Add(chat.Citation{DocumentID: 1, Excerpt: "接送 400-123-4567"})
	if missingPhone(q, steps, refs) {
		t.Fatal("number present")
	}
}

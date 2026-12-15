package history

import (
	"GopherAI/model"
	"testing"
)

func summaryRow(id uint, turn uint, user bool, content string) model.PromptHistory {
	return model.PromptHistory{
		Message: model.Message{ID: id, IsUser: user, Content: content},
		TurnID:  turn,
	}
}

func TestEstimateTokensCountsRunes(t *testing.T) {
	if got := EstimateTokens("杭州天气"); got != 4 {
		t.Fatalf("estimateTokens = %d, want 4", got)
	}
	if got := EstimateTokens(""); got != 0 {
		t.Fatalf("estimateTokens = %d, want 0", got)
	}
}

func TestTotalTokensSumsRows(t *testing.T) {
	rows := []model.PromptHistory{
		summaryRow(1, 1, true, "杭州"),
		summaryRow(2, 1, false, "天气晴"),
	}
	if got := TotalTokens(rows); got != 5 {
		t.Fatalf("totalTokens = %d, want 5", got)
	}
	if got := TotalTokens(nil); got != 0 {
		t.Fatalf("TotalTokens(nil) = %d, want 0", got)
	}
}

func TestEstimateTokensWeightsASCIIAndImages(t *testing.T) {
	// 英文按 4 字符 1 token，不再和中文一样按字符数高估。
	if got := EstimateTokens("hello"); got != 2 {
		t.Fatalf("EstimateTokens(hello) = %d, want 2", got)
	}
	if got := EstimateTokens("hello world"); got != 3 {
		t.Fatalf("EstimateTokens(hello world) = %d, want 3", got)
	}
	// 图片不在文本里，按固定值补上。
	rows := []model.PromptHistory{
		{Message: model.Message{ID: 1, IsUser: true, Content: "图", ImageID: "img"}},
	}
	if got := TotalTokens(rows); got != 1+imageTokenEstimate {
		t.Fatalf("totalTokens with image = %d, want %d", got, 1+imageTokenEstimate)
	}
}

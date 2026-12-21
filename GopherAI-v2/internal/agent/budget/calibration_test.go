package budget_test

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/llm"
	"GopherAI/internal/llm/deepseek"
	"github.com/cloudwego/eino/schema"
	"os"
	"strings"
	"testing"
)

func TestLiveBudgetCalibration(t *testing.T) {
	if os.Getenv("GOPHERAI_TEST_CALIBRATION") != "1" {
		t.Skip("requires live calibration")
	}
	client, err := deepseek.NewChatModel(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct{ name, text string }{
		{"zh", "天气晴朗，适合出行。"}, {"en", "Weather is clear. "}, {"code", "func sum(a,b int)int{return a+b}\n"}, {"json", "{\"name\":\"test\",\"size\":32}\n"}, {"markdown", "## 标题\n- **资料**\n"},
	} {
		ctx := budget.Start(t.Context(), sample.name, "")
		msg, err := llm.Generate(ctx, metrics.FinalAnswer, llm.Manage(client, budget.Admit), []*schema.Message{schema.UserMessage("只回复 OK。以下是样本：\n" + strings.Repeat(sample.text, 40))})
		if err != nil || llm.ModelUsage(msg) == nil {
			t.Fatal(sample.name, "missing usage")
		}
	}
}

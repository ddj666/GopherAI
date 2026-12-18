package loop

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"GopherAI/internal/agent/tool"
	"GopherAI/internal/llm/deepseek"
	documenttool "GopherAI/internal/tools/document"
	"github.com/cloudwego/eino/schema"
)

// Isolate final generation from retrieval. The only supplied passage names
// an object but contains no evidence for the requested attribute.
func TestLiveMissingAttribute(t *testing.T) {
	if os.Getenv("GOPHERAI_TEST_EVIDENCE") != "1" {
		t.Skip("live model disabled")
	}
	registry, err := tool.NewRegistry(documenttool.New(nil))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	m, err := deepseek.NewChatModel(ctx)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := m.Generate(ctx, []*schema.Message{
		schema.SystemMessage(instructions(registry)),
		schema.UserMessage("资料中的储物柜保修多久？"),
		schema.AssistantMessage("", []schema.ToolCall{{ID: "call_1", Type: "function", Function: schema.FunctionCall{Name: "search_document", Arguments: `{"query":"储物柜 保修"}`}}}),
		schema.ToolMessage(`{"status":"ok","documents":[{"id":"D1","excerpt":"储物柜设在入口右侧。"}]}`, "call_1"),
	})
	if err != nil {
		t.Fatal("live generation failed")
	}
	t.Log(msg.Content)
	if !strings.ContainsAny(msg.Content, "没未无缺不") || strings.Contains(msg.Content, "[D1]") {
		t.Fatal("expected unsupported attribute to be declined without citation")
	}
}

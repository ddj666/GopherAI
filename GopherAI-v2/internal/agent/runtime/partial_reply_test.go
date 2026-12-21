package runtime

import (
	"GopherAI/config"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/tools/weather"
	"context"
	"github.com/cloudwego/eino/schema"
	"os"
	"strings"
	"testing"
	"time"
)

func TestV221P18(t *testing.T) {
	old := config.AgentSettings()
	t.Chdir(t.TempDir())
	if err := os.Mkdir("config", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("config/config.toml", []byte("[agent]\nplanningEnabled=true\nparallelEnabled=true"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.InitConfig(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { config.GetConfig().Agent = old })
	call := func(id, name, args string) schema.ToolCall {
		return schema.ToolCall{ID: id, Function: schema.FunctionCall{Name: name, Arguments: args}}
	}
	var ordinary string
	for _, stream := range []bool{false, true} {
		m := &scriptedChat{replies: []*schema.Message{
			schema.AssistantMessage("", []schema.ToolCall{call("plan", "submit_plan", `{"goal":"天气","tasks":[{"id":"A","name":"杭州天气","tool":"get_weather","requiredFacts":["杭州"]},{"id":"B","name":"上海天气","tool":"get_weather","requiredFacts":["上海"]}]}`)}),
			schema.AssistantMessage("", []schema.ToolCall{call("a", "get_weather", `{"city":"杭州","taskIds":["A"]}`), call("b", "get_weather", `{"city":"上海","taskIds":["B"]}`)}), stoppedReply("无")}}
		runner := New(m, func(RunRequest, *citation.Registry) (Tools, error) {
			reg, err := tool.NewRegistry(weather.New("fixture", func(ctx context.Context, city string) (string, error) {
				if city == "杭州" {
					return hangzhou, nil
				}
				<-ctx.Done()
				return "", ctx.Err()
			}, func(string, string) tool.Result { return tool.Result{} }, nil))
			return Tools{Registry: reg}, err
		})
		var p *chat.Plan
		var text strings.Builder
		q := "杭州和上海天气"
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second+140*time.Millisecond)
		result, err := runner.Run(ctx, RunRequest{Question: q, Messages: []*schema.Message{schema.UserMessage(q)}, Stream: stream}, EventSink{Plan: func(_ string, v *chat.Plan) error { p = v; return nil }, Delta: func(s string) error { text.WriteString(s); return nil }})
		cancel()
		if err != nil || p == nil || m.calls != 3 {
			t.Fatal(err, p, m.calls)
		}
		p.Finish("completed")
		if p.Status != "partial" || p.Reason != "timeout" || p.Tasks[0].Status != "completed" || p.Tasks[1].Status != "blocked" || !strings.Contains(result.Content, "5.0°C") || !strings.Contains(result.Content, "上海天气查询超时") {
			t.Fatal(result.Content, p)
		}
		if !stream {
			ordinary = result.Content
		} else if ordinary != result.Content || text.String() != ordinary {
			t.Fatal("different delivery")
		}
	}
}

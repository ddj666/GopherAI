package runtime

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/tools/weather"
	"context"
	"github.com/cloudwego/eino/schema"
	"testing"
)

func TestV222E09(t *testing.T) {
	for _, q := range []string{"现在天气如何", "我从杭州出发，帮我查活动举办地天气", "根据文档查举办城市天气"} {
		n := 0
		entry := weather.New("", func(context.Context, string) (string, error) { n++; return "晴", nil }, func(city, src string) tool.Result { return weather.VerifySource(city, src, q, nil, nil) }, nil)
		reg, _ := tool.NewRegistry(entry)
		m := &scriptedChat{replies: []*schema.Message{
			schema.AssistantMessage("", []schema.ToolCall{{ID: "w", Function: schema.FunctionCall{Name: "get_weather", Arguments: `{"city":"杭州"}`}}}), stoppedReply("请确认"), stoppedReply("请确认")}}
		runner := New(m, func(RunRequest, *citation.Registry) (Tools, error) { return Tools{Registry: reg}, nil })
		out, err := runner.Run(t.Context(), RunRequest{Question: q, Messages: []*schema.Message{schema.UserMessage(q)}}, EventSink{})
		if err != nil || n != 0 || len(out.Steps) == 0 || out.Steps[0].Status != "failed" {
			t.Fatal(q, n, err)
		}
	}
}

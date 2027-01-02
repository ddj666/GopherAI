package memory

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	modelusage "GopherAI/internal/llm"
	"GopherAI/internal/textutil"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

const summaryInstructions = `用中文概括较早对话的话题和待办，细节可用 expand_turn 取回。
不要写引用编号、回答问题、臆造或记录密码、密钥、令牌等凭证。长期决定、偏好和约束只写入 memories，不写入 summary。
只有用户明确确认的原句才可进入 memories。助手建议、用户疑问、假设和从资料转述的事实不算用户确认。content 必须是对应用户消息里含有确认措辞的连续原话。sourceMessageId 使用该条用户消息的 ID。kind 只用 decision、preference、constraint。key 用短小稳定的名称；同一事项改变时复用已有 key。写出本批相关且最新的事项，未发现则返回空数组。
仅输出 JSON，例如 {"summary":"对话讨论了开发计划。","memories":[{"kind":"decision","key":"database","content":"项目确定使用 MySQL","sourceMessageId":128}]}。`

const maxSummaryRunes = 2000

// NewSummarizer 用统一模型入口创建摘要器：每次摘要单独取一个模型实例，
// 与聊天、图片描述共用同一注入方式，便于替换为模拟模型。
func NewSummarizer(provider modelusage.ModelProvider) Summarizer {
	return func(ctx context.Context, previous string, history []*schema.Message, keys []string) (StructuredSummary, error) {
		chat, err := provider.NewChatModel(ctx)
		if err != nil {
			return StructuredSummary{}, err
		}
		return summarizeWith(ctx, chat, previous, history, keys)
	}
}

func summarizeWith(ctx context.Context, chat model.ToolCallingChatModel, previous string, history []*schema.Message, keys ...[]string) (StructuredSummary, error) {
	var transcript strings.Builder
	for _, message := range history {
		if message == nil || strings.TrimSpace(message.Content) == "" {
			continue
		}
		if message.Role == schema.User {
			if id, ok := message.Extra[SummarySourceID].(uint); ok {
				fmt.Fprintf(&transcript, "用户 ID=%d：", id)
			} else {
				transcript.WriteString("用户：")
			}
		} else {
			transcript.WriteString("助手：")
		}
		transcript.WriteString(strings.TrimSpace(message.Content))
		transcript.WriteByte('\n')
	}
	if transcript.Len() == 0 {
		return StructuredSummary{}, errors.New("empty history")
	}
	request := "较早对话：\n" + transcript.String()
	if strings.TrimSpace(previous) != "" {
		request = "已有摘要：\n" + previous + "\n\n" + request
	}
	if len(keys) > 0 && len(keys[0]) > 0 {
		request = "已有事项名称：" + strings.Join(keys[0], "、") + "\n\n" + request
	}
	reply, err := modelusage.Generate(ctx, metrics.Summary, modelusage.Manage(chat, budget.Admit), []*schema.Message{
		schema.SystemMessage(summaryInstructions), schema.UserMessage(request),
	})
	if err != nil {
		return StructuredSummary{}, err
	}
	if len(reply.ToolCalls) > 0 || modelusage.IncompleteReply(reply) {
		return StructuredSummary{}, errors.New("incomplete summary")
	}
	var output StructuredSummary
	raw := strings.TrimSpace(reply.Content)
	if body, fenced := strings.CutPrefix(raw, "```json"); fenced {
		raw = strings.TrimSpace(strings.TrimSuffix(body, "```"))
	}
	if json.Unmarshal([]byte(raw), &output) != nil {
		return StructuredSummary{}, errors.New("invalid structured summary")
	}
	output.Summary, _ = textutil.TruncateRunes(strings.TrimSpace(output.Summary), maxSummaryRunes, false)
	output.Memories = output.Memories[:min(len(output.Memories), 20)]
	if output.Summary == "" && len(output.Memories) == 0 {
		return StructuredSummary{}, errors.New("empty summary")
	}
	return output, nil
}

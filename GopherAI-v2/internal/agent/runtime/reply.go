package runtime

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/domain/chat"
	modelusage "GopherAI/internal/llm"
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// finalAnswerNotice 追加在最终回答前，用 user 角色而不是 system：
// 末尾 system 消息是否被上游接受尚未实测，而改写 messages[0] 会让最终回答
// 从第一个 token 起就失去前缀缓存，代价比提示本身大得多。
// 最终调用继续带工具定义、保持 tool_choice=auto，和工具轮共用前缀；
// 上游在 tool_choice=none 时不计工具定义，会让最终这一跳整段前缀失效。
const finalAnswerNotice = "工具阶段已结束。不要再调用工具，依据已有结果直接写出最终答案；缺少的信息请说明。文档事实使用支持该句的本轮引用。天气工具返回 sourceRef 时，请用同一编号标注查到的地点。"

// 仅对实际查过资料的回答补充本轮证据边界。
func evidenceNotice(base string, steps []chat.ToolStep, refs *citation.Registry) string {
	for _, step := range steps {
		if step.Name != "search_document" {
			continue
		}
		if len(refs.DocumentIDs()) == 0 {
			return base + "本轮未取得资料原文。按工具状态区分未上传、选择失效、读取失败和未命中。仅说明实际限制，不推断资料不存在该事实，不使用资料编号，不复述检索过程。"
		}
		return base + `只答所问字段，日期和单位完整保留，不重复总结。逐项按下列情形回答：
每项先写实际值，再紧跟支持该值的 excerpt 的完整 id，格式如「具体值[D1]」。按本轮实际编号替换示例，不能只写编号、裸数字或占位符。比较文件时原值引用原文件，新值引用新文件。仅有转述时说明未查到另一份原文。
单纯缺少字段时只写本轮资料未找到什么、无法确认，不推断否定，不列其他内容，不附编号。
先核对事项、字段和适用条件。以局部正文和章节为准，多场文件名不能证明场次。不得将其他场次的金额和地点填入缺失项。取消免费不说明现价，未公布时说明取消和未知两点。服务端标为缺失的字段不可按已确认输出。单一有效值直接回答，相同值合并引用。只有旧版时标明历史值和来源，说明当前值无法确认，缺失或未提及不构成冲突。不同值分别引用，明确生效、替代或优先级时说明变更并采用适用值。只有同条件下多个有效说法互不相容才称冲突并请用户确认。
询问变更原因时必须先核对前提。若只查到原安排，按两部分回答：先指出原文涉及的活动名称和原安排并标注来源，再说明无法证实变更及原因。此时原安排是有效证据，不能只答未查到。`
	}
	if len(steps) == 0 {
		return base + "仅问基础定义时限三句话、120字以内，不展开底层细节或代码块。"
	}
	return base
}

func generateModelReply(
	ctx context.Context, requestID, notice string, withTools model.ToolCallingChatModel, references *citation.Registry, promptTokens *int,
	messages []*schema.Message, lastContent string, stream func(string) error,
) (string, []chat.Citation, error) {
	// 最终调用继续携带工具定义并保持 auto，和工具轮共用前缀；用尾部提示禁止再调用工具。
	// 上游在 tool_choice=none 时不计工具定义，最终这一跳会整段失去前缀，所以不再用 none。
	managed := modelusage.Manage(withTools, budget.Admit)
	finalMode := model.WithToolChoice(schema.ToolChoiceForbidden)
	if notice != "" {
		for i := len(messages) - 1; i >= 0; i-- {
			if messages[i].Role != schema.User {
				continue
			}
			q := messages[i].Content
			if len(q) <= 480 && strings.ContainsAny(q, "，；、") {
				notice += "\n再次核对原问题中的每一项，比较要列出各方结论，只有用户询问历史时才提历史。原问题：" + q
			}
			break
		}
		messages = append(messages, schema.UserMessage(notice))
		finalMode = model.WithToolChoice(schema.ToolChoiceAllowed)
	}

	deliver := stream
	var citationStream *citation.Stream
	if deliver != nil {
		citationStream = references.Stream(deliver)
		stream = citationStream.Push
	}
	finalize := func(raw string) (string, []chat.Citation, error) {
		text, invalid := references.Clean(citation.DiscardIncomplete(raw))
		if invalid > 0 {
			log.Printf("auto chat request=%s invalid_citations=%d", requestID, invalid)
		}
		if citationStream != nil {
			if err := citationStream.Flush(); err != nil {
				return "", nil, err
			}
		}
		if strings.TrimSpace(text) == "" {
			const noEvidence = "目前没有足够的资料依据，暂时无法确认。"
			text += noEvidence
			if deliver != nil {
				if err := deliver(noEvidence); err != nil {
					return "", nil, err
				}
			}
		}
		return text, references.Sources(text), nil
	}

	if stream == nil {
		reply, err := modelusage.Generate(ctx, metrics.FinalAnswer, managed, messages, finalMode)
		if err != nil {
			return "", nil, err
		}
		if len(reply.ToolCalls) > 0 || modelusage.IncompleteReply(reply) || strings.TrimSpace(reply.Content) == "" {
			// 模型没遵守尾部提示时，退回强制不调用工具；这一跳会失去前缀，但保证有答案。
			reply, err = modelusage.Generate(ctx, metrics.AnswerFallback, managed, messages, model.WithToolChoice(schema.ToolChoiceForbidden))
			if err != nil {
				return "", nil, err
			}
			if len(reply.ToolCalls) > 0 || modelusage.IncompleteReply(reply) || strings.TrimSpace(reply.Content) == "" {
				if strings.TrimSpace(lastContent) != "" {
					log.Printf("auto chat request=%s final fallback=last_tool_content", requestID)
					return finalize(lastContent)
				}
				return "", nil, errors.New("incomplete final reply")
			}
		}
		modelusage.LogUsage(requestID, "final", reply)
		*promptTokens = modelusage.PromptTokensOf(reply)
		return finalize(reply.Content)
	}

	started := time.Now()
	reader, closeStream, err := modelusage.OpenStream(ctx, managed, messages, finalMode)
	if err != nil {
		return "", nil, err
	}
	defer closeStream()
	var answer strings.Builder
	var finished bool
	for {
		chunk, err := reader.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", nil, err
		}
		if len(chunk.ToolCalls) > 0 {
			// 尾部提示没能阻止模型继续调用工具；不把工具调用当正文，流结束后再降级。
			continue
		}
		if modelusage.IncompleteReply(chunk) {
			return "", nil, errors.New("incomplete final reply")
		}
		if chunk.ResponseMeta != nil && chunk.ResponseMeta.FinishReason == "stop" {
			finished = true
		}
		if modelusage.ModelUsage(chunk) != nil {
			modelusage.LogUsage(requestID, "final_stream", chunk)
			*promptTokens = modelusage.PromptTokensOf(chunk)
		}
		if chunk.Content != "" {
			if answer.Len() == 0 {
				metrics.From(ctx).FinalFirstText(started)
			}
			if err := stream(chunk.Content); err != nil {
				return "", nil, err
			}
			answer.WriteString(chunk.Content)
		}
	}
	closeStream()
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if !finished || strings.TrimSpace(answer.String()) == "" {
		if answer.Len() > 0 {
			return "", nil, errors.New("incomplete final reply")
		}
		// 流式最终调用没有正文：先退回强制不调用工具，再退回工具轮里已写出的正文。
		reply, err := modelusage.Generate(ctx, metrics.AnswerFallback, managed, messages, model.WithToolChoice(schema.ToolChoiceForbidden))
		if err == nil && len(reply.ToolCalls) == 0 && !modelusage.IncompleteReply(reply) && strings.TrimSpace(reply.Content) != "" {
			modelusage.LogUsage(requestID, "final_stream_fallback", reply)
			*promptTokens = modelusage.PromptTokensOf(reply)
			if err := stream(reply.Content); err != nil {
				return "", nil, err
			}
			return finalize(reply.Content)
		}
		if strings.TrimSpace(lastContent) != "" {
			log.Printf("auto chat request=%s final fallback=last_tool_content", requestID)
			if err := stream(lastContent); err != nil {
				return "", nil, err
			}
			return finalize(lastContent)
		}
		if errors.Is(err, budget.ErrLimit) {
			return "", nil, err
		}
		return "", nil, errors.New("incomplete final reply")
	}
	return finalize(answer.String())
}

package runtime

import (
	"GopherAI/common/metrics"
	"GopherAI/config"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/loop"
	"GopherAI/internal/agent/response"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	modelusage "GopherAI/internal/llm"
	"context"
	"errors"
	"io"
	"log"
	"os"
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
const finalAnswerNotice = citation.FinalNotice

// Keep high-risk comparisons on the full evidence contract.
func compactMode(messages []*schema.Message) bool {
	p := config.AgentSettings().PrefixCache
	if !p.Enabled || !p.StableInstructions {
		return false
	}
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == schema.User {
			return len(messages[i].MultiContent) == 0 && !loop.FullEvidence(messages[i].Content)
		}
	}
	return false
}

// 仅对实际查过资料的回答补充本轮证据边界。
func evidenceNotice(base string, steps []chat.ToolStep, refs *citation.Registry, messages []*schema.Message, reg tool.Registry) string {
	for _, step := range steps {
		if !reg.Is(step.Name, tool.Documents) {
			continue
		}
		if !refs.HasDocuments() {
			return base + "本轮未取得资料原文。按工具状态区分未上传、选择失效、读取失败和未命中。仅说明实际限制，不推断资料不存在该事实，不使用资料编号，不复述检索过程。"
		}
		if compactMode(messages) {
			return base + compactEvidence
		}
		return base + citation.EvidenceRules
	}
	return base
}

// Mark only errors originating from final inference, never errors from the
// answer sink. The caller may still have independently verified content.
type finalModelError struct {
	error
}

func (e finalModelError) Unwrap() error { return e.error }

func preserveInferenceError(err error) bool {
	issue := modelusage.ClassifyProvider(err)
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, budget.ErrLimit) || errors.Is(err, os.ErrPermission) || issue == modelusage.ProviderAuth || issue == modelusage.ProviderQuota
}

func inferFailure(err error) error {
	if preserveInferenceError(err) {
		return err
	}
	return finalModelError{error: err}
}

func replyWithPages(
	ctx context.Context, route tool.Routing, requestID, notice string, withTools model.ToolCallingChatModel, references *citation.Registry, promptTokens *int,
	messages []*schema.Message, lastContent string, stream func(string) error, pages []string, fit ...func([]*schema.Message) []*schema.Message,
) (string, error) {
	// 最终调用继续携带工具定义并保持 auto，和工具轮共用前缀；用尾部提示禁止再调用工具。
	// 上游在 tool_choice=none 时不计工具定义，最终这一跳会整段失去前缀，所以不再用 none。
	managed := modelusage.Manage(withTools, budget.Admit)
	finalMode := model.WithToolChoice(schema.ToolChoiceForbidden)
	if notice != "" {
		if route.Format.SentenceCount {
			notice += "\n按指定句数直接回答，不附加句数、字数统计或自我评价。"
		}
		if route.Format.Bold {
			notice += "\n将需加粗的字段名和字段值分别用 ** 包裹，直接在正文渲染，不能把这些字段放进代码块或行内代码。"
		}
		if route.Format.Literal || route.Format.Original {
			notice += "\n回读原文时保留标点、转义和换行。原文含代码或配置片段时按要求排版，完整保留标签和特殊字符。"
		}
		if references.HasLiteralID() {
			notice += "\n资料中实际出现的圆括号编号按原文保留。逐字保留字段名和中文圆括号内外的原文，字段名与值之间的“为”“是”和标点也必须原样抄录，不得解释为占位符或改成引用。来源另用方括号标在字段后。仅当要求回读代码时，将代码单独置于围栏内逐字输出一次。"
		}
		messages = append(messages, schema.UserMessage(notice))
		finalMode = model.WithToolChoice(schema.ToolChoiceAllowed)
	}

	if len(fit) > 0 && fit[0] != nil {
		messages = fit[0](messages)
	}
	pipe := response.New(ctx, references, stream)
	pipe.CheckHistory(pages)
	finish := func() (string, error) {
		text, err := pipe.FinishText()
		if pipe.OnlyReplacements() {
			*promptTokens = 0
		}
		if err == nil && !modelusage.HasVisibleContent(text) {
			*promptTokens = 0
			text, _, err = response.Deliver(ctx, references, "目前没有足够的资料依据，暂时无法确认。", stream)
		}
		return text, err
	}
	complete := func(text string) (string, error) {
		candidateReady(ctx)
		if modelusage.HasVisibleContent(text) {
			metrics.From(ctx).Candidate()
		}
		if err := pipe.Push(text); err != nil {
			return "", err
		}
		return finish()
	}
	// Only before publishing any model text. Both transports select the
	// same complete answer, then use their original delivery pipeline.
	fallback := func() (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		reply, usage, err := modelusage.GenerateWithUsage(ctx, metrics.AnswerFallback, managed, messages, model.WithToolChoice(schema.ToolChoiceForbidden))
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if preserveInferenceError(err) {
			return "", err
		}
		text := lastContent
		if err == nil && modelusage.CompleteText(reply) {
			modelusage.LogSettlement(requestID, "final_fallback", usage)
			*promptTokens = modelusage.SelectedPrompt(usage)
			text = reply.Content
		} else if !modelusage.HasVisibleContent(text) {
			if err == nil {
				err = errors.New("incomplete final reply")
			}
			return "", inferFailure(err)
		} else {
			log.Printf("auto chat request=%s final fallback=last_tool_content", requestID)
		}
		return complete(text)
	}
	if stream == nil {
		reply, usage, err := modelusage.GenerateWithUsage(ctx, metrics.FinalAnswer, managed, messages, finalMode)
		if err != nil {
			return "", inferFailure(err)
		}
		if !modelusage.CompleteText(reply) {
			return fallback()
		}
		modelusage.LogSettlement(requestID, "final", usage)
		*promptTokens = modelusage.SelectedPrompt(usage)
		return complete(reply.Content)
	}

	started := time.Now()
	reader, closeStream, err := modelusage.OpenStreamWithUsage(ctx, managed, messages, finalMode)
	if err != nil {
		return "", inferFailure(err)
	}
	defer closeStream()

	// The response pipeline already retains the complete validated text.
	var state finalState
	var candidate bool
	var prelude strings.Builder
	for {
		chunk, err := reader.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", inferFailure(err)
		}
		if e := state.accept(chunk); e != nil {
			return "", inferFailure(e)
		}
		if chunk.Content == "" {
			continue
		}
		body := chunk.Content
		if !candidate {
			if !modelusage.HasVisibleContent(body) {
				if len(body) > response.MaxControlBytes-prelude.Len() {
					return "", inferFailure(errors.New("final reply prelude exceeds limit"))
				}
				prelude.WriteString(body)
				continue
			}
			candidate = true
			metrics.From(ctx).Candidate()
			metrics.From(ctx).FinalFirstText(started)
			if prelude.Len() > 0 {
				body = prelude.String() + body
				prelude.Reset()
			}
		}
		if err := pipe.Push(body); err != nil {
			return "", err
		}
	}
	usage := closeStream()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !state.stop || !candidate {
		if candidate {
			return "", inferFailure(errors.New("incomplete final reply"))
		}
		return fallback()
	}
	candidateReady(ctx)
	modelusage.LogSettlement(requestID, "final_stream", usage)
	*promptTokens = modelusage.SelectedPrompt(usage)
	return finish()
}

const compactEvidence = "以本轮授权原文为依据。各项结论附支持它的完整编号如 [D1]。缺少原文时说明无法确认。保留条件、版本和单位。"

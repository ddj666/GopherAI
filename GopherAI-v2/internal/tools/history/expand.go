package history

import (
	"GopherAI/internal/agent/history"
	"GopherAI/internal/agent/tool"

	"GopherAI/internal/domain/storage"
	"context"

	"errors"
	"log"
	"strconv"

	"github.com/cloudwego/eino/schema"
)

const ExpandName = "expand_turn"

func Expand(requestID string, expand func(context.Context, history.TurnRef) (history.Expanded, error)) tool.Entry {
	entry := tool.Entry{
		Contract: tool.Contract{Partial: func(v tool.Result) []string { return v.Data }, Guide: "展开原话用 expand_turn，续读沿用真实 turnId 和 nextOffset。输出 imageId，类型 image。", Category: tool.HistoryPage, Label: "读原文", Inputs: map[string]string{"turnId": "turn"}, Outputs: map[string]string{"imageId": "image"}},
		Definition: &schema.ToolInfo{
			Name: ExpandName,
			Desc: "展开较早或摘要覆盖的一轮对话原文。",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"turnId":  {Type: schema.String, Desc: "真实编号，如 T3。与 ordinal 二选一。"},
				"offset":  {Type: schema.Integer, Desc: "从 0 开始。仅需续读时传上次的 nextOffset 和真实 turnId。"},
				"ordinal": {Type: schema.Integer, Desc: "用户说第几轮时填会话序号，从 1 开始。"},
			}),
		},
		History: true, Verbatim: true,
		Prepare: func(raw string) (tool.Call, tool.Result) {
			ref, result := tool.ParseExpand(raw)
			return tool.Call{
				Key: tool.ArgumentsKey{Text: string(ref.Kind), ID: ref.Value, Offset: ref.Offset}, Progress: "正在查看较早的对话",
				Execute: func(ctx context.Context, round int) tool.Result {
					page, err := expand(ctx, ref)
					if err != nil {
						if errors.Is(err, storage.ErrTemporary) {
							return tool.Result{Status: "unavailable", ErrorCode: "temporary_storage", Retryable: true, Message: "历史暂时不可用。"}
						}
						log.Printf("auto chat request=%s round=%d tool=expand_turn turn=%d error=%v", requestID, round, ref.Value, err)
						return tool.Result{Status: "not_found", Message: "没有这一轮对话，或它还没有完成。"}
					}
					return tool.OriginalPageWithImage(page.ID, page.Text, ref.Offset, page.ImageID)
				},
			}, result
		},
		Step: func(call tool.Call, result tool.Result) (string, string) {
			label := strconv.FormatUint(uint64(call.Key.ID), 10)
			if call.Key.Text == string(history.Ordinal) {
				label = "第 " + label + " 轮"
			} else if call.Key.Text == string(history.Exact) {
				label = "T" + label
			}
			if result.TextRange != nil && result.Truncated {
				return label, "已展开部分原文"
			}
			return label, "已展开原文"
		},
	}
	if expand == nil {
		entry.Unavailable = "本轮无法展开早期对话。"
	}
	return entry
}

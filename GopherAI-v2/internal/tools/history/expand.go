package history

import (
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/document"
	"GopherAI/internal/domain/storage"
	"context"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/schema"
)

const ExpandName = "expand_turn"

func Expand(requestID string, expand func(context.Context, uint) (string, error)) tool.Entry {
	entry := tool.Entry{
		Definition: &schema.ToolInfo{
			Name: ExpandName,
			Desc: "展开较早或摘要覆盖的一轮对话原文。",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"turnId": {Type: schema.String, Desc: "上下文里 [T编号] 中的编号，或第几轮的序号（第 1 轮填 1）。", Required: true},
			}),
		},
		History: true, Verbatim: true,
		Prepare: func(raw string) (tool.Call, tool.Result) {
			id, result := ParseExpand(raw)
			return tool.Call{
				Key: tool.ArgumentsKey{ID: id}, Progress: "正在查看较早的对话",
				Execute: func(ctx context.Context, round int) tool.Result {
					text, err := expand(ctx, id)
					if err != nil {
						if errors.Is(err, storage.ErrTemporary) {
							return tool.Result{Status: "unavailable", ErrorCode: "temporary_storage", Retryable: true, Message: "历史暂时不可用。"}
						}
						log.Printf("auto chat request=%s round=%d tool=expand_turn turn=%d error=%v", requestID, round, id, err)
						return tool.Result{Status: "not_found", Message: "没有这一轮对话，或它还没有完成。"}
					}
					return tool.Result{Status: "ok", Data: []string{text}}
				},
			}, result
		},
		Step: func(call tool.Call, _ tool.Result) (string, string) {
			return "第 " + strconv.FormatUint(uint64(call.Key.ID), 10) + " 轮", "已展开原文"
		},
	}
	if expand == nil {
		entry.Unavailable = "本轮无法展开早期对话。"
	}
	return entry
}

func ParseExpand(raw string) (uint, tool.Result) {
	var args map[string]string
	if json.Unmarshal([]byte(raw), &args) != nil {
		return 0, tool.Result{Status: "invalid", Message: "工具参数需要是字符串。"}
	}
	value := strings.TrimSpace(args["turnId"])
	value = strings.TrimPrefix(value, "T")
	value = strings.TrimPrefix(value, "t")
	value = strings.TrimPrefix(value, "第")
	value = strings.TrimSuffix(value, "轮")
	id, ok := document.ParseID(strings.TrimSpace(value))
	if !ok {
		return 0, tool.Result{Status: "invalid", Message: "需要上下文里 [T编号] 中的编号，或第几轮的序号。"}
	}
	return id, tool.Result{}
}

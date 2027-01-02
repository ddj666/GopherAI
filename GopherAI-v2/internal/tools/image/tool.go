package image

import (
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/identity"
	"context"
	"encoding/json"
	"log"
	"strings"

	"github.com/cloudwego/eino/schema"
)

const Name = "describe_image"

func New(requestID string, describe func(context.Context, string) (string, error)) tool.Entry {
	entry := tool.Entry{
		Contract: tool.Contract{Partial: func(v tool.Result) []string { return v.Data }, Guide: "历史图片按有效 imageId 调用 describe_image。", Category: tool.Media, Label: "识别图片", Inputs: map[string]string{"imageId": "image"}},
		Definition: &schema.ToolInfo{
			Name: Name,
			Desc: "只查当前不可见的历史图片描述。",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"imageId": {Type: schema.String, Desc: "历史图片的编号，来自图片标注里的 imageId。", Required: true},
			}),
		},
		Prepare: func(raw string) (tool.Call, tool.Result) {
			id, result := ParseArguments(raw)
			return tool.Call{
				Key: tool.ArgumentsKey{Text: id}, Input: id, Progress: "正在查看图片",
				Execute: func(ctx context.Context, round int) tool.Result {
					text, err := describe(ctx, id)
					if err != nil {
						log.Printf("auto chat request=%s round=%d tool=describe_image image=%s error=%v", requestID, round, id, err)
						return tool.Result{Status: "not_found", Message: "没有这张图片的描述。"}
					}
					return tool.Result{Status: "ok", Data: []string{text}}
				},
			}, result
		},
		Step: func(call tool.Call, _ tool.Result) (string, string) {
			return "图片 " + call.Input, "已读取图片描述"
		},
	}
	if describe == nil {
		entry.Unavailable = "本轮无法查询图片描述。"
	}
	return entry
}

func ParseArguments(raw string) (string, tool.Result) {
	var args map[string]string
	if json.Unmarshal([]byte(raw), &args) != nil {
		return "", tool.Result{Status: "invalid", Message: "工具参数需要是字符串。"}
	}
	id := strings.TrimSpace(args["imageId"])
	if !identity.IsUUID(id) {
		return "", tool.Result{Status: "invalid", Message: "需要历史图片的编号。"}
	}
	return id, tool.Result{}
}

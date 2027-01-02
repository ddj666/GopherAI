package history

import (
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/storage"
	"context"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/schema"
)

const SearchName = "search_history"

type Lookup func(context.Context, string, int) ([]tool.HistoryMatch, error)

func Search(requestID string, lookup Lookup) tool.Entry {
	entry := tool.Entry{
		Contract: tool.Contract{Partial: func(v tool.Result) []string {
			var lines []string
			for _, m := range v.History {
				if m.TurnID > 0 && strings.TrimSpace(m.Excerpt) != "" {
					lines = append(lines, m.Excerpt)
				}
			}
			return lines
		}, Guide: "需要检索较早记录时用 search_history，摘录不足时用 expand_turn。输出 turnId，类型 turn。", Category: tool.HistorySearch, Label: "查历史", Outputs: map[string]string{"turnId": "turn"}},
		Definition: &schema.ToolInfo{
			Name: SearchName,
			Desc: "查当前会话早期对话，返回轮次和摘录。上传资料用 search_document。",
			ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
				"query": {Type: schema.String, Desc: "用空格分隔最多六个短检索词，例如 数据库 最终决定。", Required: true},
				"limit": {Type: schema.Integer, Desc: "返回 1 至 5 条，默认 3。"},
			}),
		},
		History: true,
		Prepare: func(raw string) (tool.Call, tool.Result) {
			query, limit, result := parseSearch(raw)
			return tool.Call{
				Key:   tool.ArgumentsKey{Text: strings.ToLower(query), ID: uint(limit)},
				Input: query, Progress: "正在查找较早的对话",
				Execute: func(ctx context.Context, _ int) tool.Result {
					matches, err := lookup(ctx, query, limit)
					switch {
					case err != nil:
						if errors.Is(err, storage.ErrTemporary) {
							return tool.Result{Status: "unavailable", ErrorCode: "temporary_storage", Retryable: true, Message: "历史暂时不可用。"}
						}
						log.Printf("auto chat request=%s search history failed: %v", requestID, err)
						return tool.Result{Status: "unavailable", Message: "暂时无法查找较早对话。"}
					case len(matches) == 0:
						return tool.Result{Status: "no_match", Message: "较早对话中没找到这些关键词，可以换词再查。"}
					default:
						return tool.Result{Status: "ok", History: matches}
					}
				},
			}, result
		},
		Step: func(call tool.Call, result tool.Result) (string, string) {
			if result.Status == "ok" {
				return call.Input, "找到 " + strconv.Itoa(len(result.History)) + " 轮较早对话"
			}
			return call.Input, ""
		},
	}
	if lookup == nil {
		entry.Unavailable = "本轮无法查找较早对话。"
	}
	return entry
}

func parseSearch(raw string) (string, int, tool.Result) {
	var args struct {
		Query string `json:"query"`
		Limit *int   `json:"limit"`
	}
	if json.Unmarshal([]byte(raw), &args) != nil {
		return "", 0, invalidSearch()
	}
	query := strings.Join(strings.Fields(args.Query), " ")
	limit := 3
	if args.Limit != nil {
		limit = *args.Limit
	}
	if query == "" || utf8.RuneCountInString(query) > 120 || len(strings.Fields(query)) > 6 || limit < 1 || limit > 5 {
		return "", 0, invalidSearch()
	}
	return query, limit, tool.Result{}
}

func invalidSearch() tool.Result {
	return tool.Result{Status: "invalid", Message: "请提供最多六个短检索词，返回条数为 1 至 5。"}
}

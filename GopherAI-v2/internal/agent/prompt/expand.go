package prompt

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/history"
	memorypolicy "GopherAI/internal/domain/memory"
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

const expandTextRunes = 4000

// errTurnNotFound 表示 expand_turn 指向的轮次不属于本会话，或还没有完成。
var errTurnNotFound = errors.New("没有这一轮对话。")

// expandTurn 取回某一轮的原文，供 expand_turn 工具使用。
// 助手回复的过滤规则与上下文一致：必须可追溯且涉及的文件都在本轮范围内。
// 图片不随文本展开，只附一行说明。
func (b *Builder) Expand(ctx context.Context, scope history.Scope, turnID uint) (string, []uint, error) {
	if !scope.AllowsExpandedTurn(turnID) {
		return "", nil, errTurnNotFound
	}
	rows, err := b.store.TurnRows(ctx, scope, turnID)
	if err != nil {
		return "", nil, err
	}
	if len(rows) == 0 {
		// 模型常把「第 1 轮」写成编号 1，而真实轮次键是稀疏的消息 ID；
		// 原始编号查不到时，再按会话内已完成轮次的序号解析一次。
		resolved, err := b.store.ResolveOrdinal(ctx, scope, turnID)
		if err != nil {
			return "", nil, err
		}
		if resolved == 0 || !scope.AllowsExpandedTurn(resolved) {
			return "", nil, errTurnNotFound
		}
		rows, err = b.store.TurnRows(ctx, scope, resolved)
		if err != nil {
			return "", nil, err
		}
		if len(rows) == 0 {
			return "", nil, errTurnNotFound
		}
	}
	var question, reply, imageNote string
	var sources []uint
	for i := range rows {
		entry := &rows[i]
		text := strings.TrimSpace(entry.Content)
		if entry.IsUser {
			if memorypolicy.Sensitive(text) {
				continue
			}
			if question == "" {
				question = text
			}
			if entry.ImageID != "" {
				imageNote = "（这一轮带图片，图片不随文本展开。）"
			}
			continue
		}
		if !scope.AllowsAssistant(entry) || memorypolicy.Sensitive(text) {
			continue
		}
		text = strings.TrimSpace(citation.WithoutDocumentMarkers(text))
		if text == "" {
			continue
		}
		if reply != "" {
			reply += "\n"
		}
		reply += text
		sources = append(sources, entry.ContextDocumentIDs...)
	}
	var builder strings.Builder
	builder.WriteString("第 T")
	builder.WriteString(strconv.FormatUint(uint64(turnID), 10))
	builder.WriteString(" 轮原文：\n")
	if question != "" {
		builder.WriteString("用户：")
		builder.WriteString(question)
		builder.WriteString("\n")
	}
	if reply != "" {
		builder.WriteString("助手：")
		builder.WriteString(reply)
	} else {
		builder.WriteString("助手回复不可用：没有可追溯的来源，或涉及的文件不在本轮资料范围内。")
	}
	if imageNote != "" {
		builder.WriteString("\n")
		builder.WriteString(imageNote)
	}
	text := builder.String()
	if utf8.RuneCountInString(text) > expandTextRunes {
		text = clipRunes(text, expandTextRunes) + "\n（原文过长已截断。）"
	}
	return text, sources, nil
}

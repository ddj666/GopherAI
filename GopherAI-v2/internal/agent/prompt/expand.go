package prompt

import (
	"GopherAI/common/metrics"

	"GopherAI/internal/agent/history"
	memorypolicy "GopherAI/internal/domain/memory"
	"context"
	"errors"
	"strconv"
	"strings"
)

// errTurnNotFound 表示 expand_turn 指向的轮次不属于本会话，或还没有完成。
var errTurnNotFound = errors.New("没有这一轮对话。")

// expandTurn 取回某一轮的原文，供 expand_turn 工具使用。
// 助手回复的过滤规则与上下文一致：必须可追溯且涉及的文件都在本轮范围内。
// 图片不随文本展开，只附一行说明。
func (b *Builder) Expand(ctx context.Context, scope history.Scope, ref history.TurnRef) (history.Expanded, []uint, error) {
	var empty history.Expanded
	if !scope.AllowsExpandedTurn(ref.Value) {
		return empty, nil, errTurnNotFound
	}
	turnID := ref.Value
	var rows []promptHistory
	var err error
	if ref.Kind == history.Exact || ref.Kind == history.Legacy {
		metrics.From(ctx).Count(metrics.HistoryReads, 1)
		rows, err = b.store.TurnRows(ctx, scope, turnID)
		if err != nil {
			return empty, nil, err
		}
	}
	if ref.Kind == history.Ordinal || (ref.Kind == history.Legacy && len(rows) == 0) {
		turnID, err = b.store.ResolveOrdinal(ctx, scope, ref.Value)
		if err != nil {
			return empty, nil, err
		}
		if !scope.AllowsExpandedTurn(turnID) {
			return empty, nil, errTurnNotFound
		}
		metrics.From(ctx).Count(metrics.HistoryReads, 1)
		rows, err = b.store.TurnRows(ctx, scope, turnID)
		if err != nil {
			return empty, nil, err
		}
	}
	if len(rows) == 0 {
		return empty, nil, errTurnNotFound
	}
	var question, reply, imageNote, imageID string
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
				imageID = entry.ImageID
				imageNote = "（这一轮带图片，图片不随文本展开。）"
			}
			continue
		}
		if !memorypolicy.Sensitive(text) {
			appendAssistant(scope, entry, &reply, &sources)
		}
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
	return history.Expanded{ID: turnID, Text: builder.String(), ImageID: imageID}, sources, nil
}

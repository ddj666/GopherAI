package prompt

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/history"
	"GopherAI/internal/textutil"

	"slices"
	"strconv"
	"strings"
)

const (
	// replyUnavailable 标注助手回复被过滤掉，避免缺段被当成「这一轮没有回答」。
	replyUnavailable = "助手回复不可用"
	foldedPrefix     = "较早对话（时间顺序，[T编号] 表示折叠轮次）\n"
)

const (
	// 折叠区单轮估算 token 达到该值才出桩，其余轮次保留原文。
	foldTurnTokens = 800
	// foldRegionTokens 是折叠区单次渲染的估算 token 硬上限。正常情况下摘要把折叠区压到
	// summaryHeadroom 以下，只有摘要持续失败时才会触到；超出后剩余轮次只给编号范围，
	// 避免失败退避期间把单条请求撑到上游上下文之外。
	foldRegionTokens = history.TokenBudget
	// 桩里问题、回复各自截断的字符数。
	foldStubRunes = 60
)

// textTokens 只数文本，用于折叠区渲染：图片本来就不进折叠区，
// 不应该把带图的早期轮次挤成桩。
func textTokens(rows []promptHistory) int {
	total := 0
	for i := range rows {
		total += history.EstimateTokens(rows[i].Content)
	}
	return total
}

func clipRunes(text string, limit int) string {
	clipped, _ := textutil.TruncateRunes(text, limit, true)
	return clipped
}

// foldOverflowLine 说明折叠区因扫描上限没有加载哪一段。
// 折叠区保留最近的一批行，未加载的是夹在摘要上界与最早已加载轮次之间的轮次，
// 所以同时给出上下界；轮次编号不连续，用「之后/之前」而不是区间。
func foldOverflowLine(after, firstLoaded uint) string {
	loaded := "T" + strconv.FormatUint(uint64(firstLoaded), 10)
	if after == 0 {
		return "轮次编号小于 " + loaded + " 的对话超过加载上限，可用 expand_turn 按编号展开。"
	}
	return "轮次编号在 T" + strconv.FormatUint(uint64(after), 10) + " 之后、" + loaded +
		" 之前的对话超过加载上限，可用 expand_turn 按编号展开。"
}

// stubLine 渲染被折叠轮次的桩：保留可寻址的轮次编号和开头摘录。
func stubLine(turn uint, question, reply string, replyAvailable bool, imageNote string) string {
	var builder strings.Builder
	builder.WriteString("[T")
	builder.WriteString(strconv.FormatUint(uint64(turn), 10))
	builder.WriteString("] ")
	if question != "" {
		builder.WriteString("用户：")
		builder.WriteString(clipRunes(question, foldStubRunes))
		builder.WriteString(imageNote)
		builder.WriteString(" ｜ ")
	}
	if replyAvailable {
		builder.WriteString("助手：")
		builder.WriteString(clipRunes(reply, foldStubRunes))
	} else {
		builder.WriteString(replyUnavailable)
	}
	builder.WriteString(" ｜ 需要原文用 expand_turn(T")
	builder.WriteString(strconv.FormatUint(uint64(turn), 10))
	builder.WriteString(")")
	return builder.String()
}

// foldRows 把按轮次倒序取回的折叠区行截成最近的 history.ScanRows 行，并按时间升序返回。
// 只保留最近的行：折叠区紧贴原文窗口，越靠近窗口的轮次越可能被追问；
// 丢掉的是最旧的行。截断点可能落在一轮中间，这时丢掉最旧的不完整轮次，
// 避免只渲染「助手：…」而没有对应问题。
func foldRows(rows []promptHistory) ([]promptHistory, bool) {
	truncated := len(rows) > history.ScanRows
	if truncated {
		rows = rows[:history.ScanRows]
	}
	slices.Reverse(rows)
	if truncated && len(rows) > 0 && !rows[0].IsUser {
		oldest := rows[0].TurnID
		for len(rows) > 0 && rows[0].TurnID == oldest {
			rows = rows[1:]
		}
	}
	return rows, truncated
}

// foldLimitLine 说明折叠区已达长度上限，剩余轮次没有渲染但可以按编号展开。
func foldLimitLine(first, last uint) string {
	return "折叠区已达长度上限，轮次编号在 T" + strconv.FormatUint(uint64(first), 10) +
		" 与 T" + strconv.FormatUint(uint64(last), 10) +
		" 之间的对话未加载，可用 expand_turn 按编号展开。"
}

// Keep each question and answer together, including their provenance.
type foldBlock struct {
	lines     []string
	documents []uint
}

func flattenFold(blocks []foldBlock) (lines []string, documents []uint) {
	for _, b := range blocks {
		lines = append(lines, b.lines...)
		documents = append(documents, b.documents...)
	}
	slices.Sort(documents)
	return lines, slices.Compact(documents)
}

// foldBlocks 把折叠区的行按轮次分组并渲染成按时间顺序的文本行。
// 估算 token 达到 foldTurnTokens 的轮次出桩，其余保留原文。
// 助手回复的过滤规则与原文窗口一致：必须可追溯且涉及的文件都在本轮范围内。
// truncated 表示 rows 之前还有未加载的轮次，after 是摘要覆盖到的轮次键，用来给出上下界。
func foldBlocks(rows []promptHistory, allowed []uint, truncated bool, after uint, noLookup bool) (blocks []foldBlock, complete bool) {
	complete = len(rows) > 0 && !truncated && after == 0
	scope := history.Scope{DocumentIDs: allowed}
	rendered := 0
	for start := 0; start < len(rows); {
		if rendered >= foldRegionTokens {
			complete = false
			if !noLookup {
				blocks = append(blocks, foldBlock{lines: []string{foldLimitLine(rows[start].TurnID, rows[len(rows)-1].TurnID)}})
			}
			break
		}
		end := start + 1
		for end < len(rows) && rows[end].TurnID == rows[start].TurnID {
			end++
		}
		group := rows[start:end]
		start = end

		var lines []string
		var documents []uint
		question, reply, imageNote := "", "", ""
		filtered := false
		for i := range group {
			entry := &group[i]
			text := strings.TrimSpace(entry.Content)
			if entry.IsUser {
				if question == "" {
					question = text
				}
				if entry.ImageID != "" {
					imageNote = "（带图片，imageId=" + entry.ImageID + "）"
				}
				continue
			}
			if !appendAssistant(scope, entry, &reply, &documents) {
				filtered = true
			}
		}

		turnTokens := textTokens(group)
		if turnTokens >= foldTurnTokens || rendered+turnTokens > foldRegionTokens {
			complete = false
			line := stubLine(group[0].TurnID, question, reply, reply != "", imageNote)
			if noLookup {
				line = strings.TrimSuffix(line, " ｜ 需要原文用 expand_turn(T"+strconv.FormatUint(uint64(group[0].TurnID), 10)+")")
			}
			blocks = append(blocks, foldBlock{lines: []string{line}, documents: documents})
			rendered += history.EstimateTokens(line)
			continue
		}
		if question != "" {
			lines = append(lines, "用户："+question+imageNote)
		}
		if reply != "" {
			lines = append(lines, "助手："+reply)
		} else if filtered {
			// 显式标注，避免模型把「没有助手回答」误读成「这一轮助手没答」。
			lines = append(lines, replyUnavailable)
		}
		if len(lines) > 0 {
			blocks = append(blocks, foldBlock{lines: lines, documents: documents})
		}
		rendered += turnTokens
	}
	if truncated && len(rows) > 0 {
		if !noLookup {
			blocks = append(blocks, foldBlock{lines: []string{foldOverflowLine(after, rows[0].TurnID)}})
		}
	}
	return blocks, complete
}

// A denied turn needs a placeholder in folded history. An empty reply does not.
func appendAssistant(scope history.Scope, entry *promptHistory, reply *string, documents *[]uint) bool {
	if !history.AllowsAssistant(scope, entry) {
		return false
	}
	text := strings.TrimSpace(citation.WithoutDocumentMarkers(strings.TrimSpace(entry.Content)))
	if text != "" {
		if *reply != "" {
			*reply += "\n"
		}
		*reply += text
		*documents = append(*documents, entry.ContextDocumentIDs...)
	}
	return true
}

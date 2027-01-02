package loop

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/tool"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"GopherAI/internal/textutil"

	"github.com/cloudwego/eino/schema"
)

type toolResult = tool.Result

const (
	// maxToolResultChars 是单条工具结果进入上下文的字符预算，超出就按压缩卡片返回。
	maxToolResultChars = 6000
	// toolCompactionTrigger 是旧轮次工具结果的累计字符门槛，累计不超过它就不压缩，
	// 避免小会话为了省几百字符而白白破坏已经建立的前缀缓存。
	// 实测：短资料检索结果约 300 字符，长资料单条上限约 3,200 字符。门槛取单条预算
	// 6,000：只有两条以上旧结果才压缩，不为一条旧结果丢掉整段前缀。
	toolCompactionTrigger = maxToolResultChars
	// verbatimToolResultChars 是必须无损的结果（expand_turn 原文）的单条预算。
	verbatimToolResultChars = tool.OriginalPayloadLimit
	// compactExcerptChars 是压缩卡片里每段摘录和每条数据保留的字符数。
	compactExcerptChars = 200
	// minimalExcerptChars 是压缩卡片仍然超预算时退到的第二档摘录长度。
	minimalExcerptChars = 40
	compactNote         = "内容已压缩，引用时仍使用原编号。"
	minimalNote         = "结果过长已省略，引用编号仍然有效。"
)

// toolRecord 记录一条工具结果在 messages 里的位置、所属轮次和当前发送的文本。
type toolRecord struct {
	targets   []tool.Target
	step, key string
	tasks     []string
	name      string
	cached    bool
	index     int
	round     int
	callID    string
	result    toolResult
	payload   string
	state     string
	compacted bool
	// verbatim 标记必须无损保留的结果（expand_turn 取回的原文），不参与旧轮次压缩。
	verbatim bool
}

func (r *toolRecord) setPayload(messages []*schema.Message, payload string) {
	r.payload = payload
	messages[r.index] = schema.ToolMessage(payload, r.callID)
}

func truncateRunes(text string, limit int) (string, bool) {
	return textutil.TruncateRunes(text, limit, true)
}

// compactToolResult 把工具结果压成卡片：保留编号、来源和摘录开头。
// 原始结果不会被修改，引用校验仍然使用完整摘录。
func compactToolResult(result toolResult) toolResult {
	return compactToolResultWith(result, compactExcerptChars, compactNote)
}

// minimalToolResult 是第二档压缩：摘录更短，并丢掉数据和文件清单。
func minimalToolResult(result toolResult) toolResult {
	compacted := compactToolResultWith(result, minimalExcerptChars, minimalNote)
	compacted.Data = nil
	compacted.Files = nil
	return compacted
}

// compactToolResultWith 复制切片后再截断，调用方持有的原始结果保持不变。
func compactToolResultWith(result toolResult, excerptChars int, note string) toolResult {
	compacted := result
	truncated := false
	shorten := func(value string) string {
		text, cut := truncateRunes(value, excerptChars)
		truncated = truncated || cut
		return text
	}
	compacted.Message = shorten(result.Message)
	compacted.Documents = slices.Clone(result.Documents)
	for i := range compacted.Documents {
		compacted.Documents[i].Excerpt = shorten(result.Documents[i].Excerpt)
	}
	compacted.Data = slices.Clone(result.Data)
	for i, value := range result.Data {
		compacted.Data[i] = shorten(value)
	}
	compacted.Files = slices.Clone(result.Files)
	for i := range compacted.Files {
		compacted.Files[i].FileName = shorten(result.Files[i].FileName)
	}
	if truncated && compacted.Message == "" {
		compacted.Message = note
	}
	return compacted
}

func marshalToolResult(result toolResult) (string, bool) {
	// Only the model copy needs a breadcrumb. Public citations keep the stored title.
	copied := false
	for i, ref := range result.Documents {
		var path []string
		for _, title := range ref.Headings.Path {
			if title != "" {
				path = append(path, title)
			}
		}
		if len(path) > 1 {
			if !copied {
				copied = true
				result.Documents = slices.Clone(result.Documents)
			}
			result.Documents[i].Heading = strings.Join(path, " / ")
		}
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return "", false
	}
	return string(payload), true
}

func withinToolBudget(payload string) bool {
	return utf8.RuneCountInString(payload) <= maxToolResultChars
}

func withinVerbatimBudget(payload string) bool {
	return utf8.RuneCountInString(payload) <= verbatimToolResultChars
}

// compactedPayload 按 full、compact、minimal、仅状态 四档依次降级，返回第一档不超预算的文本。
func compactedPayload(result toolResult) string {
	for _, level := range []func(toolResult) toolResult{compactToolResult, minimalToolResult} {
		if payload, ok := marshalToolResult(level(result)); ok && withinToolBudget(payload) {
			return payload
		}
	}
	if payload, ok := marshalToolResult(toolResult{Status: result.Status, Message: minimalNote, ErrorCode: result.ErrorCode, Correction: result.Correction}); ok {
		return payload
	}
	return "{}"
}

// toolPayload 生成进入上下文的工具结果文本，超过预算时按压缩卡片返回。
func toolPayload(result toolResult) string {
	return toolPayloadFor(result, false)
}

// toolPayloadFor 为必须无损的结果放宽单条预算，其余结果仍按 maxToolResultChars 压缩。
func toolPayloadFor(result toolResult, verbatim bool) string {
	if verbatim {
		if payload, ok := tool.EncodeOriginal(result); ok {
			return payload
		}
		return `{"status":"limit","message":"原文片段超出工具预算，无法完整返回。"}`
	}
	if payload, ok := marshalToolResult(result); ok && withinToolBudget(payload) {
		return payload
	}
	return compactedPayload(result)
}

// compactToolMessages 把 round 小于 keepFrom 的工具结果压成卡片，保留最近轮次的完整结果。
// 压缩会改写已发送过的消息，后续跳的前缀缓存会因此失效，所以只在旧结果累计超过
// toolCompactionTrigger 时才动手；已经压缩过的记录不会重复改写。
func compactToolMessages(messages []*schema.Message, records []toolRecord, keepFrom int) {
	total := 0
	for i := range records {
		if !records[i].verbatim && !records[i].compacted && records[i].round < keepFrom {
			total += utf8.RuneCountInString(records[i].payload)
		}
	}
	if total <= toolCompactionTrigger {
		return
	}
	for i := range records {
		record := &records[i]
		if record.verbatim || record.compacted || record.round >= keepFrom {
			continue
		}
		payload := compactedPayload(record.result)
		if payload != record.payload {
			record.setPayload(messages, payload)
		}
		record.compacted = true
	}
}

// modelMessages 只精简交给模型的副本。每次按压缩后的可见内容判断，不能引用已经被裁掉的正文。
func modelMessages(messages []*schema.Message, records []toolRecord) []*schema.Message {
	if len(records) == 0 {
		return messages
	}
	out := append([]*schema.Message(nil), messages...)
	type responseKey struct{ name, payload string }
	type excerptKey struct {
		doc, section uint
		id, text     string
	}
	seen := make(map[excerptKey]bool)
	calls := make(map[responseKey]string)
	for _, r := range records {
		key := responseKey{r.name, r.payload}
		if prior := calls[key]; !r.verbatim && r.cached && prior != "" && r.result.Status == "ok" {
			repeat := toolResult{Status: "ok", Message: "同前次工具结果 " + prior}
			if payload := toolPayload(repeat); len(payload) < len(r.payload) {
				out[r.index] = schema.ToolMessage(payload, r.callID)
				continue
			}
		}
		if calls[key] == "" {
			calls[key] = r.callID
		}
		if len(r.result.Documents) == 0 {
			continue
		}
		var visible toolResult
		if json.Unmarshal([]byte(r.payload), &visible) != nil {
			continue
		}
		// 重复段落只给编号，避免把空摘录和零值行号当成新证据。
		docs := make([]any, len(visible.Documents))
		changed := false
		for i, ref := range visible.Documents {
			docs[i] = ref
			if ref.ID == "" || ref.DocumentID == 0 || ref.Excerpt == "" {
				continue
			}
			k := excerptKey{ref.DocumentID, ref.SectionID, ref.ID, ref.Excerpt}
			if seen[k] {
				docs[i] = struct {
					ID string `json:"id"`
				}{ref.ID}
				changed = true
				continue
			}
			seen[k] = true
			if ref.Heading != "" && strings.Contains(strings.SplitN(ref.Excerpt, "\n", 2)[0], ref.Heading) {
				ref.Heading = ""
				docs[i] = ref
				changed = true
			}
		}
		if changed {
			payload, err := json.Marshal(struct {
				toolResult
				Documents []any `json:"documents"`
			}{visible, docs})
			if err == nil && len(payload) < len(r.payload) {
				out[r.index] = schema.ToolMessage(string(payload), r.callID)
			}
		}
	}
	addStageContext(out, records)
	return out
}

// Preserve call IDs and explicit history reads. Rebuild all duplicate references
// after each change so they can never point to a removed payload.
func fitTools(ctx context.Context, messages []*schema.Message, records []toolRecord, keepFrom int, stage metrics.ModelStage, defs ...*schema.ToolInfo) []*schema.Message {
	if len(records) == 0 {
		return messages
	}
	before, _ := budget.EstimateFor(ctx, messages)
	for _, r := range records {
		if r.compacted {
			full, _ := budget.EstimateFor(ctx, []*schema.Message{schema.ToolMessage(toolPayloadFor(r.result, r.verbatim), r.callID)})
			current, _ := budget.EstimateFor(ctx, messages[r.index:r.index+1])
			before += max(0, full-current)
		}
	}
	compactToolMessages(messages, records, keepFrom)
	out := modelMessages(messages, records)
	room := budget.Room(budget.WithTools(ctx, defs), stage)
	size, _ := budget.EstimateFor(ctx, out)
	// Only the latest task snapshot is authoritative. Under pressure discard
	// superseded hints before shortening source excerpts or touching history.
	if size > room && dropEarlierStates(records) {
		out = modelMessages(messages, records)
		size, _ = budget.EstimateFor(ctx, out)
	}
	for i := range records {
		if size <= room {
			break
		}
		r := &records[i]
		if r.verbatim || r.compacted || r.round >= keepFrom {
			continue
		}
		payload := compactedPayload(r.result)
		if len(payload) >= len(r.payload) {
			continue
		}
		r.setPayload(messages, payload)
		r.compacted = true
		out = modelMessages(messages, records)
		size, _ = budget.EstimateFor(ctx, out)
	}
	budget.RecordToolTrim(ctx, before-size)
	return out
}

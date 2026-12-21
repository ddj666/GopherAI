package loop

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/budget"
	"GopherAI/internal/agent/tool"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	domain "GopherAI/model"

	"github.com/cloudwego/eino/schema"
)

func longToolResult() toolResult {
	return toolResult{
		Status: "ok",
		Documents: []domain.DocumentCitation{
			{ID: "D1", DocumentID: 1, FileName: "活动.md", Heading: "地点", Excerpt: strings.Repeat("杭州活动现场。", 800)},
			{ID: "D2", DocumentID: 2, FileName: "交通.txt", Heading: "车站", Excerpt: strings.Repeat("最近车站是西门站。", 800)},
		},
		Data:  []string{strings.Repeat("气温 19 度。", 800)},
		Files: []tool.DocumentName{{ID: 1, FileName: strings.Repeat("长文件名", 400)}},
	}
}

func TestTruncateRunes(t *testing.T) {
	if text, cut := truncateRunes("杭州天气", 10); cut || text != "杭州天气" {
		t.Fatalf("short text must stay intact: %q %v", text, cut)
	}
	if text, cut := truncateRunes("杭州天气", 2); !cut || text != "杭州…" {
		t.Fatalf("long text must be cut by runes: %q %v", text, cut)
	}
	if text, cut := truncateRunes("杭州天气", 0); cut || text != "杭州天气" {
		t.Fatalf("non-positive limit must not cut: %q %v", text, cut)
	}
}

func TestCompactToolResultKeepsCitationsAndOriginal(t *testing.T) {
	original := longToolResult()
	compacted := compactToolResult(original)

	if len(compacted.Documents) != 2 || compacted.Documents[0].ID != "D1" || compacted.Documents[1].ID != "D2" {
		t.Fatalf("compaction must keep every citation id: %+v", compacted.Documents)
	}
	if compacted.Documents[0].FileName != "活动.md" || compacted.Documents[0].Heading != "地点" {
		t.Fatalf("compaction must keep the source: %+v", compacted.Documents[0])
	}
	if utf8.RuneCountInString(compacted.Documents[0].Excerpt) > compactExcerptChars+1 {
		t.Fatalf("excerpt was not truncated: %d", utf8.RuneCountInString(compacted.Documents[0].Excerpt))
	}
	if compacted.Message != compactNote {
		t.Fatalf("compacted result must explain itself: %q", compacted.Message)
	}
	if utf8.RuneCountInString(original.Documents[0].Excerpt) != len([]rune(strings.Repeat("杭州活动现场。", 800))) {
		t.Fatal("compaction must not touch the original excerpt used for citation checks")
	}
	if len(original.Data) != 1 || utf8.RuneCountInString(original.Data[0]) != len([]rune(strings.Repeat("气温 19 度。", 800))) {
		t.Fatal("compaction must not touch the original data")
	}
}

func TestToolPayloadStaysWithinBudget(t *testing.T) {
	small := toolResult{Status: "ok", Message: "晴。"}
	if payload := toolPayload(small); payload != `{"status":"ok","message":"晴。"}` {
		t.Fatalf("small result must be sent in full: %s", payload)
	}

	payload := toolPayload(longToolResult())
	if !withinToolBudget(payload) {
		t.Fatalf("payload exceeds the budget: %d", utf8.RuneCountInString(payload))
	}
	var decoded toolResult
	if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
		t.Fatalf("payload must stay valid JSON: %v", err)
	}
	if decoded.Status != "ok" || len(decoded.Documents) != 2 || decoded.Documents[1].ID != "D2" {
		t.Fatalf("compacted payload must keep status and citation ids: %+v", decoded)
	}

	huge := toolResult{Status: "ok", Message: strings.Repeat("说明", 20000), Data: []string{strings.Repeat("数据", 20000)}}
	hugePayload := toolPayload(huge)
	if !withinToolBudget(hugePayload) {
		t.Fatalf("fallback payload exceeds the budget: %d", utf8.RuneCountInString(hugePayload))
	}
	var fallback toolResult
	if err := json.Unmarshal([]byte(hugePayload), &fallback); err != nil {
		t.Fatalf("fallback payload must stay valid JSON: %v", err)
	}
}

func toolMessages(records []toolRecord) []*schema.Message {
	messages := []*schema.Message{schema.SystemMessage("instructions")}
	for _, record := range records {
		for len(messages) < record.index {
			messages = append(messages, schema.UserMessage("filler"))
		}
		messages = append(messages, schema.ToolMessage(record.payload, record.callID))
	}
	return messages
}

func TestCompactToolMessagesOnlyTouchesOldRounds(t *testing.T) {
	// 旧轮次按未压缩的完整结果进入上下文，才能触发门槛。
	old := longToolResult()
	recent := longToolResult()
	oldFull, _ := marshalToolResult(old)
	recentFull, _ := marshalToolResult(recent)
	records := []toolRecord{
		{index: 1, round: 0, callID: "call-1", result: old, payload: oldFull},
		{index: 2, round: 1, callID: "call-2", result: recent, payload: recentFull},
	}
	messages := toolMessages(records)

	compactToolMessages(messages, records, 1)
	if !records[0].compacted || records[1].compacted {
		t.Fatalf("only the old round may be compacted: %+v", records)
	}
	if messages[1].ToolCallID != "call-1" || !withinToolBudget(messages[1].Content) {
		t.Fatalf("old tool message was not replaced with a card: %+v", messages[1])
	}
	if messages[2].Content != records[1].payload {
		t.Fatal("the latest round must keep its full result")
	}

	first := messages[1].Content
	recentFull = messages[2].Content
	compactToolMessages(messages, records, 2)
	if messages[1].Content != first || !records[0].compacted {
		t.Fatal("compaction must be idempotent for already compacted records")
	}
	if !records[1].compacted || messages[2].Content == recentFull {
		t.Fatal("the newest round must be compacted once it is no longer the latest")
	}
	if !withinToolBudget(messages[2].Content) || messages[2].ToolCallID != "call-2" {
		t.Fatalf("compacted recent message is wrong: %+v", messages[2])
	}
}

func TestExpandedTurnPayloadStaysVerbatim(t *testing.T) {
	// 最坏情况：4000 个字符全是换行，序列化后每个换行占两个字符。
	text := strings.Repeat("\n", 4000)
	result := toolResult{Status: "ok", Data: []string{text}}
	full, ok := marshalToolResult(result)
	if !ok || withinToolBudget(full) {
		t.Fatalf("fixture must exceed the ordinary budget: %d", utf8.RuneCountInString(full))
	}
	if !withinVerbatimBudget(full) {
		t.Fatalf("fixture must fit the verbatim budget: %d", utf8.RuneCountInString(full))
	}
	payload := toolPayloadFor(result, true)
	if payload != full {
		t.Fatalf("an expanded turn must reach the model verbatim, got %d chars", utf8.RuneCountInString(payload))
	}
	var decoded toolResult
	if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Data) != 1 || decoded.Data[0] != text {
		t.Fatal("an expanded turn must survive serialization unchanged")
	}
}

func TestCompactToolMessagesKeepsVerbatimResults(t *testing.T) {
	old := longToolResult()
	expanded := toolResult{Status: "ok", Data: []string{strings.Repeat("原文", 1500)}}
	oldFull, _ := marshalToolResult(old)
	records := []toolRecord{
		{index: 1, round: 0, callID: "call-1", result: old, payload: oldFull},
		{index: 2, round: 0, callID: "call-2", result: expanded, payload: toolPayload(expanded), verbatim: true},
	}
	messages := toolMessages(records)

	compactToolMessages(messages, records, 1)
	if !records[0].compacted {
		t.Fatal("an ordinary old result must still be compacted")
	}
	if records[1].compacted || messages[2].Content != records[1].payload {
		t.Fatal("an expanded turn must stay verbatim")
	}
}

func TestCompactToolMessagesSkipsSmallSessions(t *testing.T) {
	small := toolResult{Status: "ok", Message: "晴。"}
	records := []toolRecord{
		{index: 1, round: 0, callID: "call-1", result: small, payload: toolPayload(small)},
	}
	messages := toolMessages(records)

	compactToolMessages(messages, records, 1)
	if records[0].compacted || messages[1].Content != records[0].payload {
		t.Fatal("small tool results must not break the prefix cache")
	}
}

func TestModelMessagesPreserveVisibleEvidence(t *testing.T) {
	ref := domain.DocumentCitation{ID: "D1", DocumentID: 1, SectionID: 3, FileName: "a", Excerpt: strings.Repeat("活动原文", 80)}
	other := ref
	other.ID, other.DocumentID = "D2", 2
	a := toolResult{Status: "ok", Documents: []domain.DocumentCitation{ref}}
	b := toolResult{Status: "ok", Documents: []domain.DocumentCitation{ref, other}}
	records := []toolRecord{
		{index: 1, name: "search_document", callID: "a", result: a, payload: toolPayload(a)},
		{index: 2, name: "search_document", callID: "b", result: b, payload: toolPayload(b)},
		{index: 3, name: "search_document", callID: "c", result: b, payload: toolPayload(b), cached: true},
	}
	raw := toolMessages(records)
	got := modelMessages(raw, records)
	if !strings.Contains(got[2].Content, `{"id":"D1"}`) || strings.Count(got[1].Content+got[2].Content+got[3].Content, ref.Excerpt) != 2 || !strings.Contains(got[2].Content, "D1") || !strings.Contains(got[2].Content, "D2") || got[3].ToolCallID != "c" || got[3].Content == raw[3].Content || raw[2].Content != toolPayload(b) {
		t.Fatal(got)
	}
	records[0].payload = compactedPayload(a)
	got = modelMessages(toolMessages(records), records)
	if strings.Count(got[2].Content, ref.Excerpt) != 2 {
		t.Fatal("full excerpt lost after earlier compaction")
	}
}

func TestMixedToolBudget(t *testing.T) {
	ctx := budget.Start(t.Context(), "mixed", "")
	doc := toolResult{Status: "ok", Documents: []domain.DocumentCitation{{ID: "D1", DocumentID: 1, FileName: "a.md", Excerpt: strings.Repeat("杭州", 1400)}}}
	raw := strings.Repeat("历史原文", 900)
	var msgs []*schema.Message
	var records []toolRecord
	for i, id := range []string{"doc", "again", "original", "weather"} {
		name := []string{"search_document", "search_document", "expand_turn", "get_weather"}[i]
		result := doc
		if i == 2 {
			result = toolResult{Status: "ok", Message: raw}
		}
		if i == 3 {
			result = toolResult{Status: "ok", Message: "杭州晴"}
		}
		payload := toolPayloadFor(result, i == 2)
		msgs = append(msgs, schema.AssistantMessage("", []schema.ToolCall{{ID: id, Function: schema.FunctionCall{Name: name}}}))
		records = append(records, toolRecord{name: name, index: len(msgs), round: i, callID: id, result: result, payload: payload, verbatim: i == 2, cached: i == 1})
		msgs = append(msgs, schema.ToolMessage(payload, id))
	}
	msgs = append([]*schema.Message{schema.UserMessage(strings.Repeat("问", 18000))}, msgs...)
	for i := range records {
		records[i].index++
	}
	out := fitTools(ctx, msgs, records, 3, metrics.FinalAnswer)
	for _, r := range records {
		if out[r.index].ToolCallID != out[r.index-1].ToolCalls[0].ID {
			t.Fatal(r.callID)
		}
	}
	for i, s := range []string{"D1", "同前次工具结果 doc", raw, "杭州晴"} {
		if !strings.Contains(out[records[i].index].Content, s) {
			t.Fatal(i)
		}
	}
	_, done, _, err := budget.Hold(ctx, metrics.FinalAnswer, out, nil)
	if err != nil {
		t.Fatal(err)
	}
	done(nil)
}

package memory

import (
	"GopherAI/internal/agent/history"
	memorypolicy "GopherAI/internal/domain/memory"
	"GopherAI/model"
	"strings"
	"testing"
	"time"
)

func summaryRow(id uint, turn uint, user bool, content string) promptHistory {
	return promptHistory{
		Message: model.Message{ID: id, IsUser: user, Content: content},
		TurnID:  turn,
	}
}

func TestShouldSummarize(t *testing.T) {
	cases := []struct {
		name        string
		hasOverflow bool
		estimated   int
		last        int
		want        bool
	}{
		{"没有溢出", false, history.TokenBudget * 2, history.TokenBudget * 2, false},
		{"估算达到预算", true, history.TokenBudget, 0, true},
		{"真实用量达到预算", true, 0, history.TokenBudget, true},
		{"两者都未达到", true, history.TokenBudget - 1, history.TokenBudget - 1, false},
	}
	for _, item := range cases {
		got := shouldSummarize(item.hasOverflow, item.estimated, item.last)
		if got != item.want {
			t.Fatalf("%s: shouldSummarize = %v, want %v", item.name, got, item.want)
		}
	}
}

// 失败退避按摘要版本判断：窗口内不再尝试，窗口结束或版本变化后恢复。
func TestInBackoff(t *testing.T) {
	clock := newTestClock()
	manager := New(nil, nil)
	manager.Now = clock.Now
	current := memorypolicy.Version{MemoryRevision: 1, SummaryRevision: 1}
	if manager.inBackoff(model.SessionSummary{}, current) {
		t.Fatal("没有失败记录时不应进入退避")
	}
	failed := model.SessionSummary{LastAttemptAt: clock.Now(), AttemptRevision: 1}
	if !manager.inBackoff(failed, current) {
		t.Fatal("刚失败时应进入退避窗口")
	}
	clock.Advance(9 * time.Minute)
	if !manager.inBackoff(failed, current) {
		t.Fatal("失败后 9 分钟仍在退避窗口内")
	}
	clock.Advance(2 * time.Minute)
	if manager.inBackoff(failed, current) {
		t.Fatal("失败后 11 分钟应恢复生成")
	}
	recent := model.SessionSummary{LastAttemptAt: clock.Now(), AttemptRevision: 2}
	if !manager.inBackoff(recent, memorypolicy.Version{MemoryRevision: 2, SummaryRevision: 2}) {
		t.Fatal("同一摘要版本的新失败仍应退避")
	}
	if manager.inBackoff(recent, memorypolicy.Version{MemoryRevision: 2, SummaryRevision: 3}) {
		t.Fatal("摘要版本变化后不应继续退避")
	}
}

func TestSelectSummaryBatchStopsAtHeadroomAndKeepsTurn(t *testing.T) {
	// 每行 10 个字符、每轮 2 行，headroom 20。
	// 累加到第 3 行时剩余 10 已低于 headroom，但第 3 行属于第 2 轮，必须把整轮补齐。
	rows := []promptHistory{
		summaryRow(1, 1, true, strings.Repeat("字", 10)),
		summaryRow(2, 1, false, strings.Repeat("字", 10)),
		summaryRow(3, 2, true, strings.Repeat("字", 10)),
		summaryRow(4, 2, false, strings.Repeat("字", 10)),
	}
	batch, upTo, tokens := selectSummaryBatch(rows, 20)
	if upTo != 2 || len(batch) != 4 || tokens != 40 {
		t.Fatalf("got batch=%d upTo=%d tokens=%d, want 4/2/40", len(batch), upTo, tokens)
	}
}

func TestSelectSummaryBatchKeepsHeadroom(t *testing.T) {
	// 每行 10 个字符、每行一轮，headroom 20：压到剩余低于 20 为止，剩下一轮留给折叠区。
	rows := []promptHistory{
		summaryRow(1, 1, true, strings.Repeat("字", 10)),
		summaryRow(2, 2, true, strings.Repeat("字", 10)),
		summaryRow(3, 3, true, strings.Repeat("字", 10)),
		summaryRow(4, 4, true, strings.Repeat("字", 10)),
		summaryRow(5, 5, true, strings.Repeat("字", 10)),
	}
	batch, upTo, tokens := selectSummaryBatch(rows, 20)
	if len(batch) != 4 || upTo != 4 || tokens != 40 {
		t.Fatalf("got batch=%d upTo=%d tokens=%d, want 4/4/40", len(batch), upTo, tokens)
	}
	if remaining := history.TotalTokens(rows) - tokens; remaining >= 20 {
		t.Fatalf("remaining overflow = %d, want below the headroom", remaining)
	}
}

func TestSelectSummaryBatchBelowHeadroomTakesOldestTurn(t *testing.T) {
	// 剩余一开始就低于 headroom：只压最旧的一整轮。
	rows := []promptHistory{
		summaryRow(1, 1, true, "短问题"),
		summaryRow(2, 1, false, "短回答"),
		summaryRow(3, 2, true, "更晚的问题"),
		summaryRow(4, 2, false, "更晚的回答"),
	}
	batch, upTo, tokens := selectSummaryBatch(rows, 100)
	if len(batch) != 2 || upTo != 1 {
		t.Fatalf("expected the oldest whole turn with upTo 1, got batch=%d upTo=%d", len(batch), upTo)
	}
	if tokens != history.EstimateTokens("短问题")+history.EstimateTokens("短回答") {
		t.Fatalf("unexpected token total %d", tokens)
	}
}

func TestSelectSummaryBatchEmptyRows(t *testing.T) {
	batch, upTo, tokens := selectSummaryBatch(nil, summaryHeadroom)
	if batch != nil || upTo != 0 || tokens != 0 {
		t.Fatalf("expected empty result, got batch=%v upTo=%d tokens=%d", batch, upTo, tokens)
	}
}

func TestSummaryInputFiltersOutOfScopeReplies(t *testing.T) {
	batch := []promptHistory{
		{Message: model.Message{ID: 1, IsUser: true, Content: "车站在哪里？"}, TurnID: 1},
		{
			Message: model.Message{ID: 2, IsUser: false, Content: "在蓝杉七号 [D1]"},
			TurnID:  1, TrackedDocuments: true, ContextDocumentIDs: []uint{7},
		},
		{
			Message: model.Message{ID: 3, IsUser: false, Content: "旧范围的回答 [D2]"},
			TurnID:  1, TrackedDocuments: true, ContextDocumentIDs: []uint{9},
		},
		{Message: model.Message{ID: 4, IsUser: false, Content: "没有来源记录"}, TurnID: 1},
	}
	input, documents := summaryInput(batch, []uint{7}, nil)
	if len(input) != 2 {
		t.Fatalf("expected the question and the in-scope reply, got %d messages", len(input))
	}
	if input[1].Content != "在蓝杉七号" {
		t.Fatalf("citation marker was not stripped: %q", input[1].Content)
	}
	if len(documents) != 1 || documents[0] != 7 {
		t.Fatalf("documents = %v, want [7]", documents)
	}
}

func TestSummaryCandidatesContinueOverflowIntoWindow(t *testing.T) {
	overflow := []promptHistory{
		summaryRow(8, 8, true, "旧问题"),
		summaryRow(9, 8, false, "旧回答"),
	}
	// autoPrompt 的窗口是倒序的，summaryCandidates 必须翻成时间顺序接在溢出区之后。
	window := []promptHistory{
		summaryRow(6, 20, false, "新回答"),
		summaryRow(5, 20, true, "新问题"),
		summaryRow(4, 19, false, "回答"),
		summaryRow(3, 19, true, "问题"),
	}
	got := summaryCandidates(overflow, window, history.TokenBudget+1)
	wantTurns := []uint{8, 8, 19, 19, 20, 20}
	if len(got) != len(wantTurns) {
		t.Fatalf("candidates = %#v, want %d rows", got, len(wantTurns))
	}
	for i := range wantTurns {
		if got[i].TurnID != wantTurns[i] {
			t.Fatalf("candidates[%d].TurnID = %d, want %d", i, got[i].TurnID, wantTurns[i])
		}
	}
}

func TestSummaryCandidatesCoverOverflowBeforeWindow(t *testing.T) {
	overflow := []promptHistory{
		summaryRow(8, 8, true, "旧问题"),
		summaryRow(9, 8, false, "旧回答"),
	}
	window := []promptHistory{
		summaryRow(6, 20, false, "新回答"),
		summaryRow(5, 20, true, "新问题"),
	}
	batch, upTo, _ := selectSummaryBatch(summaryCandidates(overflow, window, history.TokenBudget+1), 1)
	if upTo != 20 {
		t.Fatalf("upTo = %d, want the batch to reach the window", upTo)
	}
	seen := map[uint]bool{}
	for i := range batch {
		seen[batch[i].TurnID] = true
	}
	for i := range overflow {
		if !seen[overflow[i].TurnID] {
			t.Fatalf("turn %d was skipped by the summary batch", overflow[i].TurnID)
		}
	}
}

func TestSummaryCandidatesKeepLargeOverflowOnly(t *testing.T) {
	overflow := []promptHistory{
		summaryRow(1, 1, true, strings.Repeat("字", summaryHeadroom)),
	}
	window := []promptHistory{summaryRow(2, 2, true, "窗口")}
	got := summaryCandidates(overflow, window, history.TokenBudget+1)
	if len(got) != 1 || got[0].TurnID != 1 {
		t.Fatalf("candidates = %#v, want only the overflow", got)
	}
}

func TestSummaryCandidatesDoNotExtendTruncatedOverflow(t *testing.T) {
	overflow := make([]promptHistory, 0, history.ScanRows+1)
	for i := 0; i <= history.ScanRows; i++ {
		overflow = append(overflow, summaryRow(uint(i+1), uint(i+1), true, "短"))
	}
	window := []promptHistory{summaryRow(999, 999, true, "窗口")}
	got := summaryCandidates(overflow, window, history.TokenBudget+1)
	if len(got) != len(overflow) {
		t.Fatalf("candidates = %d rows, want only the %d loaded overflow rows", len(got), len(overflow))
	}
}

func TestSummaryCandidatesUseWindowWithoutOverflow(t *testing.T) {
	window := []promptHistory{
		summaryRow(2, 2, false, "回答"),
		summaryRow(1, 1, true, "问题"),
	}
	got := summaryCandidates(nil, window, 0)
	if len(got) != 2 || got[0].ID != 1 || got[1].ID != 2 {
		t.Fatalf("candidates = %#v, want the window in time order", got)
	}
}

func TestUncoveredDropsSummarizedTurns(t *testing.T) {
	rows := []promptHistory{
		summaryRow(3, 3, true, "第三轮"),
		summaryRow(2, 2, true, "第二轮"),
		summaryRow(1, 1, true, "第一轮"),
	}
	if got := Uncovered(rows, 0); len(got) != 3 {
		t.Fatalf("without a summary every row must stay, got %d", len(got))
	}
	got := Uncovered(rows, 2)
	if len(got) != 1 || got[0].TurnID != 3 {
		t.Fatalf("uncovered = %#v, want only turn 3", got)
	}
}

func TestAscendingReversesRows(t *testing.T) {
	rows := []promptHistory{
		summaryRow(2, 1, false, "回答"),
		summaryRow(1, 1, true, "问题"),
	}
	got := ascending(rows)
	if len(got) != 2 || got[0].ID != 1 || got[1].ID != 2 {
		t.Fatalf("ascending = %#v, want the question before the reply", got)
	}
}

func TestSummaryMessageMentionsCoverage(t *testing.T) {
	summary := model.SessionSummary{Content: "摘要正文", UpToTurn: 12}
	got := SummaryMessage(summary)
	if !strings.HasPrefix(got, summaryPrefix+"摘要正文") {
		t.Fatalf("summaryMessage = %q, want the summary prefix", got)
	}
	if !strings.Contains(got, "T12") || !strings.Contains(got, "expand_turn") || !strings.Contains(got, "第 1 轮填 1") {
		t.Fatalf("summaryMessage = %q, want the coverage and ordinal hint", got)
	}
	if plain := SummaryMessage(model.SessionSummary{Content: "摘要正文"}); strings.Contains(plain, "expand_turn") {
		t.Fatalf("summaryMessage without coverage = %q, want no hint", plain)
	}
}

package prompt

import (
	"GopherAI/internal/agent/history"
	"GopherAI/model"
	"strings"
	"testing"
)

func summaryRow(id uint, turn uint, user bool, content string) promptHistory {
	return promptHistory{
		Message: model.Message{ID: id, IsUser: user, Content: content},
		TurnID:  turn,
	}
}

const historyFetchRows = history.WindowTurns * 4

func foldRow(id, turn uint, user bool, content string, tracked bool, documents ...uint) promptHistory {
	return promptHistory{
		Message:            model.Message{ID: id, IsUser: user, Content: content},
		TurnID:             turn,
		TrackedDocuments:   tracked,
		ContextDocumentIDs: documents,
	}
}

func TestTurnBoundaryKeepsWholeTurns(t *testing.T) {
	// 倒序：turn DESC, id DESC
	rows := []promptHistory{
		summaryRow(6, 3, false, "第三轮回答"),
		summaryRow(5, 3, true, "第三轮问题"),
		summaryRow(4, 2, false, "第二轮回答"),
		summaryRow(3, 2, true, "第二轮问题"),
		summaryRow(2, 1, false, "第一轮回答"),
		summaryRow(1, 1, true, "第一轮问题"),
	}
	boundary, keep, ok := turnBoundary(rows, 2)
	if !ok || boundary != 2 || keep != 4 {
		t.Fatalf("got boundary=%d keep=%d ok=%v, want 2/4/true", boundary, keep, ok)
	}
}

func TestTurnBoundaryNotEnoughTurnsKeepsEverything(t *testing.T) {
	rows := []promptHistory{
		summaryRow(2, 1, false, "回答"),
		summaryRow(1, 1, true, "问题"),
	}
	boundary, keep, ok := turnBoundary(rows, history.WindowTurns)
	if ok || boundary != 0 || keep != 2 {
		t.Fatalf("got boundary=%d keep=%d ok=%v, want 0/2/false", boundary, keep, ok)
	}
}

func TestTurnBoundaryLegacyRowsCountAsTurns(t *testing.T) {
	// 没有 turn 记录的旧消息，每行的 TurnID 等于自身 ID。
	rows := []promptHistory{
		summaryRow(3, 3, false, "旧回答"),
		summaryRow(2, 2, true, "旧问题二"),
		summaryRow(1, 1, true, "旧问题一"),
	}
	boundary, keep, ok := turnBoundary(rows, 2)
	if !ok || boundary != 2 || keep != 2 {
		t.Fatalf("got boundary=%d keep=%d ok=%v, want 2/2/true", boundary, keep, ok)
	}
}

func TestTurnBoundaryFindsTurnsWithinFetchLimit(t *testing.T) {
	// 取数上限是 history.WindowTurns * 4 行，每轮最多 2 行，
	// 所以取满时一定能找到 history.WindowTurns 个不同轮次。
	rows := make([]promptHistory, 0, historyFetchRows)
	id := uint(0)
	for turn := uint(16); turn >= 1; turn-- {
		for _, user := range []bool{false, true} {
			id++
			rows = append(rows, summaryRow(id, turn, user, "内容"))
		}
	}
	if len(rows) != historyFetchRows {
		t.Fatalf("fixture has %d rows, want %d", len(rows), historyFetchRows)
	}
	boundary, keep, ok := turnBoundary(rows, history.WindowTurns)
	if !ok || boundary != 9 || keep != 16 {
		t.Fatalf("got boundary=%d keep=%d ok=%v, want 9/16/true", boundary, keep, ok)
	}
}

func TestTurnBoundaryEmptyAndInvalidTurns(t *testing.T) {
	if boundary, keep, ok := turnBoundary(nil, history.WindowTurns); ok || boundary != 0 || keep != 0 {
		t.Fatalf("empty rows: got boundary=%d keep=%d ok=%v", boundary, keep, ok)
	}
	rows := []promptHistory{summaryRow(1, 1, true, "问题")}
	if boundary, keep, ok := turnBoundary(rows, 0); ok || boundary != 0 || keep != 1 {
		t.Fatalf("zero turns: got boundary=%d keep=%d ok=%v", boundary, keep, ok)
	}
}

func TestFoldTurnsStubsLargeTurns(t *testing.T) {
	question := strings.Repeat("问", foldStubRunes+10)
	reply := strings.Repeat("答", foldTurnTokens)
	rows := []promptHistory{
		foldRow(1, 1, true, question, false),
		foldRow(2, 1, false, reply, true, 7),
	}
	lines, documents, full := foldTurns(rows, []uint{7}, false, 0)
	if full {
		t.Fatal("stubbed history requires lookup")
	}
	want := "[T1] 用户：" + strings.Repeat("问", foldStubRunes) + "… ｜ 助手：" +
		strings.Repeat("答", foldStubRunes) + "… ｜ 需要原文用 expand_turn(1)"
	if len(lines) != 1 || lines[0] != want {
		t.Fatalf("lines = %#v, want %#v", lines, want)
	}
	if len(documents) != 1 || documents[0] != 7 {
		t.Fatalf("documents = %v, want [7]", documents)
	}
}

func TestFoldTurnsKeepsSmallTurnsVerbatim(t *testing.T) {
	rows := []promptHistory{
		foldRow(1, 1, true, "杭州天气", false),
		foldRow(2, 1, false, "晴 [D1]", true, 7),
	}
	lines, _, full := foldTurns(rows, []uint{7}, false, 0)
	if !full {
		t.Fatal("short history already included")
	}
	want := []string{"用户：杭州天气", "助手：晴"}
	if len(lines) != len(want) {
		t.Fatalf("lines = %#v, want %#v", lines, want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("lines[%d] = %q, want %q", i, lines[i], want[i])
		}
	}
}

func TestFoldTurnsFiltersUnavailableReplies(t *testing.T) {
	long := strings.Repeat("字", foldTurnTokens)
	rows := []promptHistory{
		// 大轮：回复没有来源记录，桩里标注不可用。
		foldRow(1, 1, true, "旧问题", false),
		foldRow(2, 1, false, long, false),
		// 小轮：回复超出本轮范围，只保留用户问题。
		foldRow(3, 2, true, "范围外的问题", false),
		foldRow(4, 2, false, "范围外的回答", true, 9),
	}
	lines, documents, _ := foldTurns(rows, []uint{7}, false, 0)
	if len(lines) != 3 {
		t.Fatalf("lines = %#v, want 3 lines", lines)
	}
	if !strings.Contains(lines[0], "[T1]") || !strings.Contains(lines[0], replyUnavailable) {
		t.Fatalf("stub line = %q, want the unavailable marker", lines[0])
	}
	if lines[1] != "用户：范围外的问题" {
		t.Fatalf("lines[1] = %q, want the question", lines[1])
	}
	if lines[2] != replyUnavailable {
		t.Fatalf("lines[2] = %q, want an explicit unavailable marker", lines[2])
	}
	if len(documents) != 0 {
		t.Fatalf("documents = %v, want none", documents)
	}
}

func TestFoldTurnsKeepsTimeOrder(t *testing.T) {
	long := strings.Repeat("字", foldTurnTokens)
	rows := []promptHistory{
		foldRow(1, 3, true, "第三轮", false),
		foldRow(2, 5, true, "第五轮", false),
		foldRow(3, 5, false, long, true, 7),
		foldRow(4, 9, true, "第九轮", false),
	}
	lines, _, _ := foldTurns(rows, []uint{7}, false, 0)
	if len(lines) != 3 {
		t.Fatalf("lines = %#v, want 3 lines", lines)
	}
	if lines[0] != "用户：第三轮" || !strings.HasPrefix(lines[1], "[T5]") || lines[2] != "用户：第九轮" {
		t.Fatalf("lines out of order: %#v", lines)
	}
}

func TestFoldTurnsCollectsSortedUniqueDocuments(t *testing.T) {
	rows := []promptHistory{
		foldRow(1, 1, true, "问题一", false),
		foldRow(2, 1, false, "回答一", true, 9, 7),
		foldRow(3, 2, true, "问题二", false),
		foldRow(4, 2, false, "回答二", true, 7),
		foldRow(5, 3, true, "问题三", false),
		foldRow(6, 3, false, "回答三", true, 9),
	}
	_, documents, _ := foldTurns(rows, []uint{7, 9}, false, 0)
	if len(documents) != 2 || documents[0] != 7 || documents[1] != 9 {
		t.Fatalf("documents = %v, want [7 9]", documents)
	}
}

func TestFoldRowsKeepsNewestAndMarksTruncation(t *testing.T) {
	// 与 overflowHistoryNewest 的取数一致：按轮次倒序，最新的在前。
	rows := make([]promptHistory, 0, history.ScanRows+1)
	for i := history.ScanRows + 1; i >= 1; i-- {
		rows = append(rows, foldRow(uint(i), uint(i), true, "短", false))
	}
	got, truncated := foldRows(rows)
	if !truncated {
		t.Fatal("foldRows must report truncation")
	}
	if len(got) != history.ScanRows {
		t.Fatalf("len = %d, want %d", len(got), history.ScanRows)
	}
	// 丢掉最旧的一行（T1），保留最近 400 行并翻成升序。
	if got[0].TurnID != 2 || got[len(got)-1].TurnID != history.ScanRows+1 {
		t.Fatalf("kept turns %d..%d, want 2..%d", got[0].TurnID, got[len(got)-1].TurnID, history.ScanRows+1)
	}
}

func TestFoldRowsWithoutTruncationKeepsTimeOrder(t *testing.T) {
	rows := []promptHistory{
		foldRow(2, 2, false, "回答", true, 7),
		foldRow(1, 1, true, "问题", false),
	}
	got, truncated := foldRows(rows)
	if truncated {
		t.Fatal("unexpected truncation")
	}
	if len(got) != 2 || !got[0].IsUser || got[1].IsUser {
		t.Fatalf("foldRows = %#v, want the question before the reply", got)
	}
}

func TestFoldRowsDropsPartialOldestTurn(t *testing.T) {
	rows := make([]promptHistory, 0, history.ScanRows+1)
	// 最新的 399 行是各自独立的轮次。
	for i := 0; i < history.ScanRows-1; i++ {
		rows = append(rows, foldRow(uint(1000+i), uint(1000+i), true, "短", false))
	}
	// 第 400 行是 T1 的回复，T1 的问题行在第 401 行、被上限切掉。
	rows = append(rows, foldRow(2, 1, false, "旧回答", true, 7))
	rows = append(rows, foldRow(1, 1, true, "旧问题", false))
	got, truncated := foldRows(rows)
	if !truncated {
		t.Fatal("foldRows must report truncation")
	}
	if len(got) == 0 || !got[0].IsUser {
		t.Fatalf("got = %#v, want the partial oldest turn dropped", got)
	}
	for i := range got {
		if got[i].TurnID == 1 {
			t.Fatalf("partial turn 1 must be dropped: %#v", got)
		}
	}
}

func TestFoldOverflowLineGivesBothBounds(t *testing.T) {
	line := foldOverflowLine(8, 30)
	for _, want := range []string{"T8", "T30", "之后", "之前"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line %q misses %q", line, want)
		}
	}
	if !strings.Contains(foldOverflowLine(0, 30), "小于 T30") {
		t.Fatalf("without a summary the line must use the lower bound: %q", foldOverflowLine(0, 30))
	}
}

func TestFoldTurnsMarksTruncatedRange(t *testing.T) {
	rows := []promptHistory{
		foldRow(30, 30, true, "短", false),
		foldRow(31, 31, true, "短", false),
	}
	lines, _, _ := foldTurns(rows, nil, true, 8)
	if len(lines) != 3 {
		t.Fatalf("lines = %#v, want rows plus the overflow note", lines)
	}
	if lines[2] != foldOverflowLine(8, 30) {
		t.Fatalf("last line = %q, want the overflow note", lines[2])
	}
}

func TestFoldTurnsWithoutTruncationHasNoNote(t *testing.T) {
	rows := []promptHistory{
		foldRow(1, 1, true, "短", false),
		foldRow(2, 2, true, "短", false),
	}
	lines, _, _ := foldTurns(rows, nil, false, 0)
	if len(lines) != 2 || lines[len(lines)-1] != "用户：短" {
		t.Fatalf("lines = %#v, want no overflow note", lines)
	}
}

func TestFoldTurnsStopsAtRegionCap(t *testing.T) {
	rows := make([]promptHistory, 0, history.ScanRows)
	long := strings.Repeat("字", foldTurnTokens)
	for i := 0; i < history.ScanRows; i++ {
		rows = append(rows, foldRow(uint(i+1), uint(i+1), true, long, false))
	}
	lines, _, _ := foldTurns(rows, nil, false, 0)
	if len(lines) >= len(rows) {
		t.Fatalf("lines = %d, want the region cap to stop before %d turns", len(lines), len(rows))
	}
	if !strings.Contains(lines[len(lines)-1], "长度上限") {
		t.Fatalf("last line = %q, want the region cap note", lines[len(lines)-1])
	}
}

func TestFoldTurnsMarksTurnsWithImages(t *testing.T) {
	rows := []promptHistory{
		{Message: model.Message{ID: 1, IsUser: true, Content: "这张图里有什么", ImageID: "img"}, TurnID: 1},
		foldRow(2, 1, false, "图里是一张车票", true, 7),
	}
	lines, _, _ := foldTurns(rows, []uint{7}, false, 0)
	if len(lines) != 2 || !strings.Contains(lines[0], "带图片") || !strings.Contains(lines[0], "imageId=img") {
		t.Fatalf("lines = %#v, want the image marker with imageId", lines)
	}
}

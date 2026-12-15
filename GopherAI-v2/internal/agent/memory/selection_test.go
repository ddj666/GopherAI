package memory

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"GopherAI/internal/agent/history"
	"GopherAI/model"
)

type selectionStore struct {
	fakeStore
	rows []model.SessionMemory
}

func (s *selectionStore) PromptMemories(context.Context, history.Scope, model.Message) ([]model.SessionMemory, uint64, error) {
	return s.rows, 17, nil
}

func selectForTest(t *testing.T, rows []model.SessionMemory, question string) Selection {
	t.Helper()
	manager := New(&selectionStore{rows: rows}, nil)
	got, err := manager.Select(context.Background(), history.Scope{DocumentIDs: []uint{101, 102, 103}}, model.Message{Content: question})
	if err != nil || got.Revision != 17 {
		t.Fatalf("revision=%d err=%v", got.Revision, err)
	}
	return got
}

func TestSelectSkipsMemoryWithoutGroupID(t *testing.T) {
	got := selectForTest(t, []model.SessionMemory{
		{ID: 1, MemoryGroupID: "A", MemoryKey: "前端", Content: "使用 React", Status: "active", DocumentIDs: []uint{101}},
		{ID: 2, MemoryGroupID: "B", MemoryKey: "后端", Content: "使用 Go", Status: "active", DocumentIDs: []uint{102}},
		{ID: 3, MemoryKey: "数据库", Content: "使用 MySQL", Status: "active", DocumentIDs: []uint{103}},
	}, "我的项目使用了哪些技术？")
	if !strings.Contains(got.Text, "React") || !strings.Contains(got.Text, "Go") || strings.Contains(got.Text, "MySQL") || !slices.Equal(got.Documents, []uint{101, 102}) || len(got.Items) != 2 {
		t.Fatal(got)
	}
	raw := got.Snapshot().Encode()
	snap, ok, err := DecodeSnapshot(raw, 2)
	if err != nil || !ok || len(snap.Items) != 2 || snap.Items[0].MemoryID != 1 || snap.Items[1].MemoryID != 2 || strings.Contains(raw, "MySQL") || strings.Contains(raw, "103") {
		t.Fatal(raw, err)
	}
}

func TestSelectReturnsEmptyWhenAllGroupsMissing(t *testing.T) {
	got := selectForTest(t, []model.SessionMemory{
		{ID: 1, Content: "React", Status: "active", DocumentIDs: []uint{101}},
		{ID: 2, MemoryGroupID: "   ", Content: "Go", Status: "active", DocumentIDs: []uint{102}},
	}, "使用哪些技术？")
	if got.Text != "" || len(got.Items) != 0 || len(got.Documents) != 0 || got.Snapshot().Encode() != `{"version":2,"items":[]}` {
		t.Fatal(got, got.Snapshot().Encode())
	}
}

func TestSelectSkipsMissingGroupsBeforeRanking(t *testing.T) {
	rows := []model.SessionMemory{{ID: 9, Content: "项目数据库 MySQL", Status: "active"}}
	for i := 1; i <= 8; i++ {
		rows = append(rows, model.SessionMemory{ID: uint(i), MemoryGroupID: fmt.Sprint(i), Content: "偏好", Status: "active"})
	}
	rows[8].Content = "项目"
	got := selectForTest(t, rows, "项目数据库 MySQL")
	if len(got.Items) != 8 || !slices.Equal(got.Groups(), []string{"8", "1", "2", "3", "4", "5", "6", "7"}) {
		t.Fatal(got)
	}
}

func TestSharedLineKeepsIndependentMemories(t *testing.T) {
	got := selectForTest(t, []model.SessionMemory{
		{ID: 2, MemoryGroupID: "A", MemoryKey: "框架", Content: "框架：React", DocumentIDs: []uint{101}},
		{ID: 1, MemoryGroupID: "B", MemoryKey: "框架", Content: "React", DocumentIDs: []uint{102}},
	}, "框架")
	if got.Text != "- 框架：React\n" || len(got.Items) != 2 || len(got.Documents) != 2 {
		t.Fatal(got)
	}
	remaining := got.Without([]string{"A"})
	if remaining.Text != got.Text || !slices.Equal(remaining.Documents, []uint{102}) || !slices.Equal(remaining.Groups(), []string{"B"}) {
		t.Fatal(remaining)
	}
}

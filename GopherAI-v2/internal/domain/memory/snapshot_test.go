package memory

import (
	"encoding/json"
	"errors"
	"testing"
)

// M22：当前格式按逻辑编号清理，其余条目、顺序和扩展字段保持不变。
func TestFilterSnapshotRemovesGroupOnly(t *testing.T) {
	raw := `{"version":2,"note":"keep","items":[
		{"memoryId":18,"memoryGroupId":"g1","key":"预算","content":"3000元"},
		{"memoryId":19,"memoryGroupId":"g2","key":"地点","content":"杭州","extra":{"x":1}}
	]}`
	filtered, changed, err := FilterSnapshot(raw, func(group string, _ uint) bool { return group == "g1" })
	if err != nil {
		t.Fatalf("清理失败：%v", err)
	}
	if !changed {
		t.Fatal("目标事项没有被移除")
	}
	var payload struct {
		Note  string `json:"note"`
		Items []struct {
			MemoryGroupID string         `json:"memoryGroupId"`
			Content       string         `json:"content"`
			Extra         map[string]any `json:"extra"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(filtered), &payload); err != nil {
		t.Fatalf("清理结果不是合法 JSON：%v", err)
	}
	if payload.Note != "keep" {
		t.Fatalf("扩展字段丢失：%q", payload.Note)
	}
	if len(payload.Items) != 1 || payload.Items[0].MemoryGroupID != "g2" {
		t.Fatalf("剩余条目 = %#v", payload.Items)
	}
	if payload.Items[0].Extra["x"] != float64(1) {
		t.Fatalf("条目扩展字段丢失：%#v", payload.Items[0].Extra)
	}
}

// M22：旧格式没有逻辑编号，按记忆编号集合清理。
func TestFilterSnapshotRemovesLegacyMemoryIDs(t *testing.T) {
	raw := `{"version":1,"items":[{"memoryId":18,"key":"预算","content":"3000元"},{"memoryId":19,"key":"地点","content":"杭州"}]}`
	filtered, changed, err := FilterSnapshot(raw, func(group string, id uint) bool { return id == 18 })
	if err != nil {
		t.Fatalf("清理失败：%v", err)
	}
	if !changed {
		t.Fatal("旧格式条目没有被移除")
	}
	var payload struct {
		Items []struct {
			MemoryID uint `json:"memoryId"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(filtered), &payload); err != nil {
		t.Fatalf("清理结果不是合法 JSON：%v", err)
	}
	if len(payload.Items) != 1 || payload.Items[0].MemoryID != 19 {
		t.Fatalf("剩余条目 = %#v", payload.Items)
	}
}

// 全部条目被清理后保留空的条目列表，快照仍然是已建立状态。
func TestFilterSnapshotKeepsEmptyList(t *testing.T) {
	raw := `{"version":2,"items":[{"memoryId":18,"memoryGroupId":"g1","key":"预算","content":"3000元"}]}`
	filtered, changed, err := FilterSnapshot(raw, func(group string, _ uint) bool { return group == "g1" })
	if err != nil || !changed {
		t.Fatalf("清理失败：changed=%v err=%v", changed, err)
	}
	var payload struct {
		Version int   `json:"version"`
		Items   []any `json:"items"`
	}
	if err := json.Unmarshal([]byte(filtered), &payload); err != nil {
		t.Fatalf("清理结果不是合法 JSON：%v", err)
	}
	if payload.Version != 2 || payload.Items == nil || len(payload.Items) != 0 {
		t.Fatalf("清理结果 = %#v", payload)
	}
}

// 未知版本原样保留，损坏的快照返回明确错误而不是静默改写。
func TestFilterSnapshotRejectsUnknownVersion(t *testing.T) {
	if _, changed, err := FilterSnapshot(`{"version":9,"items":[]}`, func(string, uint) bool { return true }); err != nil || changed {
		t.Fatalf("未知版本不应被改写：changed=%v err=%v", changed, err)
	}
	if _, _, err := FilterSnapshot("not-json", func(string, uint) bool { return true }); !errors.Is(err, ErrSnapshotCorrupt) {
		t.Fatalf("损坏快照的错误 = %v, want %v", err, ErrSnapshotCorrupt)
	}
}

// M24：修复历史编号后，快照里的旧编号要同步改写，其余字段保持不变。
func TestRemapSnapshotGroupsRewritesOnlyGroup(t *testing.T) {
	raw := `{"version":2,"items":[{"memoryId":18,"memoryGroupId":"g1","key":"预算","content":"3000元"}]}`
	remapped, changed, err := RemapSnapshotGroups(raw, map[string]string{"g1": "g2"})
	if err != nil || !changed {
		t.Fatalf("改写失败：changed=%v err=%v", changed, err)
	}
	var payload struct {
		Items []struct {
			MemoryID      uint   `json:"memoryId"`
			MemoryGroupID string `json:"memoryGroupId"`
			Content       string `json:"content"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(remapped), &payload); err != nil {
		t.Fatalf("改写结果不是合法 JSON：%v", err)
	}
	if len(payload.Items) != 1 || payload.Items[0].MemoryGroupID != "g2" {
		t.Fatalf("改写结果 = %#v", payload.Items)
	}
	if payload.Items[0].MemoryID != 18 || payload.Items[0].Content != "3000元" {
		t.Fatalf("改写影响了其他字段：%#v", payload.Items[0])
	}
	if _, changed, err := RemapSnapshotGroups(raw, map[string]string{"other": "g2"}); err != nil || changed {
		t.Fatalf("没有目标编号时不应改写：changed=%v err=%v", changed, err)
	}
}

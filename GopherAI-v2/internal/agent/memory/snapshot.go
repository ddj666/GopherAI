package memory

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"GopherAI/internal/agent/history"
	memorypolicy "GopherAI/internal/domain/memory"
)

// 快照格式版本与问答记录里的版本取值一致：-1 尚未建立，0 历史数据，1 旧格式，2 当前格式。
const (
	SnapshotPending = memorypolicy.SnapshotPending
	SnapshotLegacy  = memorypolicy.SnapshotLegacy
	SnapshotVersion = memorypolicy.SnapshotGroups
)

var (
	ErrSnapshotVersion = memorypolicy.ErrSnapshotVersion
	ErrSnapshotCorrupt = memorypolicy.ErrSnapshotCorrupt
)

// SnapshotItem 和 Snapshot 的格式由领域层定义，Agent 层只负责选择、恢复和渲染记忆。
type (
	SnapshotItem = memorypolicy.SnapshotItem
	Snapshot     = memorypolicy.Snapshot
)

// DecodeSnapshot 按问答记录里的版本解析快照，格式校验规则与领域层保持一致。
func DecodeSnapshot(raw string, version int) (Snapshot, bool, error) {
	return memorypolicy.DecodeSnapshot(raw, version)
}

// 单轮注入上限与实时选择保持一致：最多 8 条、总计 1,200 个字符。
const (
	memoryLineBudget = 1200
	memoryMaxItems   = 8
)

// Restore 按原问答的记忆快照还原本轮注入的记忆：排除用户已删除的事项和依赖已不可用资料的事项，
// 其余保持原问题当时的注入顺序，不重新排序。
func (m *Manager) Restore(ctx context.Context, scope history.Scope, snapshot Snapshot) (Selection, error) {
	items, err := m.resolveGroups(ctx, scope, snapshot.Items)
	if err != nil {
		return Selection{}, err
	}
	groups := make([]string, 0, len(items))
	seen := make(map[string]bool, len(items))
	for i := range items {
		group := items[i].MemoryGroupID
		if group != "" && !seen[group] {
			seen[group] = true
			groups = append(groups, group)
		}
	}
	states, revision, err := m.store.MemoryGroupStates(ctx, scope, groups)
	if err != nil {
		return Selection{}, err
	}
	candidates := make([]SnapshotItem, 0, min(memoryMaxItems, len(items)))
	for _, item := range items {
		if len(candidates) == memoryMaxItems {
			break
		}
		// 只有仍然明确有效的逻辑事项才恢复：无法确认归属的旧条目、用户已删除的事项，
		// 以及查不到当前状态的编号都不再注入，避免缺失状态时把旧内容放回模型。
		status, ok := states[item.MemoryGroupID]
		if item.MemoryGroupID == "" || !ok || status != memorypolicy.StatusActive {
			continue
		}
		if !scope.AllowsDocuments(item.DocumentIDs) {
			continue
		}
		candidates = append(candidates, item)
	}
	text, documents, kept := renderMemory(candidates)
	return Selection{Text: text, Documents: documents, Items: kept, Revision: revision}, nil
}

// resolveGroups 为旧格式快照条目补上逻辑编号，按记忆编号换算一次即可覆盖整轮。
func (m *Manager) resolveGroups(ctx context.Context, scope history.Scope, items []SnapshotItem) ([]SnapshotItem, error) {
	resolved := make([]SnapshotItem, len(items))
	copy(resolved, items)
	legacy := make([]uint, 0, len(items))
	for i := range resolved {
		if resolved[i].MemoryGroupID == "" && resolved[i].MemoryID != 0 {
			legacy = append(legacy, resolved[i].MemoryID)
		}
	}
	if len(legacy) == 0 {
		return resolved, nil
	}
	groups, err := m.store.MemoryGroupIDs(ctx, scope, legacy)
	if err != nil {
		return nil, err
	}
	for i := range resolved {
		if resolved[i].MemoryGroupID == "" {
			resolved[i].MemoryGroupID = groups[resolved[i].MemoryID]
		}
	}
	return resolved, nil
}

// renderMemory 按注入顺序渲染记忆文本，并收集真正写进上下文的条目和资料编号。
func renderMemory(items []SnapshotItem) (string, []uint, []SnapshotItem) {
	var text strings.Builder
	documents := []uint{}
	kept := make([]SnapshotItem, 0, len(items))
	budget := memoryLineBudget
	rendered := make(map[string]bool, len(items))
	for _, item := range items {
		line := "- " + item.Key + "：" + item.Content + "\n"
		if item.Key == "" || strings.HasPrefix(item.Content, item.Key+"：") || strings.HasPrefix(item.Content, item.Key+":") {
			line = "- " + item.Content + "\n"
		}
		// 文本相同的独立事项共用一行，快照仍保留各自的逻辑编号和资料范围。
		if !rendered[line] {
			runes := utf8.RuneCountInString(line)
			if runes > budget {
				continue
			}
			text.WriteString(line)
			budget -= runes
			rendered[line] = true
		}
		kept = append(kept, item)
		documents = append(documents, item.DocumentIDs...)
	}
	slices.Sort(documents)
	return text.String(), slices.Compact(documents), kept
}

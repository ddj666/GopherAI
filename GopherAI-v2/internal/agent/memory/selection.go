package memory

import (
	"GopherAI/config"
	"GopherAI/internal/agent/history"
	"GopherAI/model"
	"context"
	"sort"
	"strings"
	"unicode"
)

// Selection 是本轮实际注入模型的记忆块、涉及的资料和条目顺序。
// Revision 是选择记忆时读到的会话记忆版本，保存快照前用来发现期间的删除或修改。
type Selection struct {
	Text      string
	Documents []uint
	Items     []SnapshotItem
	Revision  uint64
}

// Groups 返回本轮涉及的逻辑事项编号，用于保存快照前核对事项是否已被删除。
func (s Selection) Groups() []string {
	groups := make([]string, 0, len(s.Items))
	seen := make(map[string]bool, len(s.Items))
	for _, item := range s.Items {
		if item.MemoryGroupID == "" || seen[item.MemoryGroupID] {
			continue
		}
		seen[item.MemoryGroupID] = true
		groups = append(groups, item.MemoryGroupID)
	}
	return groups
}

// Without 移除已经删除的逻辑事项，并按剩余条目重新渲染记忆文本和资料编号。
func (s Selection) Without(groups []string) Selection {
	if len(groups) == 0 {
		return s
	}
	drop := make(map[string]bool, len(groups))
	for _, group := range groups {
		drop[group] = true
	}
	kept := make([]SnapshotItem, 0, len(s.Items))
	for _, item := range s.Items {
		if item.MemoryGroupID != "" && drop[item.MemoryGroupID] {
			continue
		}
		kept = append(kept, item)
	}
	text, documents, items := renderMemory(kept)
	return Selection{Text: text, Documents: documents, Items: items, Revision: s.Revision}
}

// Snapshot 生成本轮的记忆快照。
func (s Selection) Snapshot() Snapshot {
	return Snapshot{Version: SnapshotVersion, Items: s.Items}
}

// Select 按问题相关性选择本轮要注入的记忆，实际写入的行数受字符预算限制。
func (m *Manager) Select(ctx context.Context, scope history.Scope, question model.Message) (Selection, error) {
	items, revision, err := m.store.PromptMemories(ctx, scope, question)
	if err != nil {
		return Selection{}, err
	}
	type rankedMemory struct {
		entry model.SessionMemory
		score int
	}
	var ranked []rankedMemory
	hints := memoryTerms(question.Content)
	for _, item := range items {
		// 无法确认逻辑归属的历史记忆不参与排序和预算分配。
		if strings.TrimSpace(item.MemoryGroupID) == "" {
			continue
		}
		if !scope.AllowsDocuments(item.DocumentIDs) {
			continue
		}
		text := strings.ToLower(item.MemoryKey + " " + item.Content)
		score := 0
		for hint := range hints {
			if strings.Contains(text, hint) {
				score++
			}
		}
		ranked = append(ranked, rankedMemory{item, score})
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	candidates := make([]SnapshotItem, 0, memoryMaxItems)
	for _, item := range ranked[:min(memoryMaxItems, len(ranked))] {
		candidates = append(candidates, SnapshotItem{
			MemoryID: item.entry.ID, MemoryGroupID: item.entry.MemoryGroupID, Key: item.entry.MemoryKey,
			Kind: item.entry.Kind, Content: item.entry.Content, SourceMessageID: item.entry.SourceMessageID,
			DocumentIDs: item.entry.DocumentIDs,
		})
	}
	p := config.AgentSettings().PrefixCache
	text, documents, kept := renderSelected(candidates, p.Enabled && p.StableMemoryOrder)
	return Selection{Text: text, Documents: documents, Items: kept, Revision: revision}, nil
}

func memoryTerms(text string) map[string]bool {
	hints := make(map[string]bool)
	for _, token := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		chars := []rune(token)
		if len(chars) > 1 {
			hints[token] = true
		}
		for i := 1; i < len(chars); i++ {
			if unicode.Is(unicode.Han, chars[i-1]) && unicode.Is(unicode.Han, chars[i]) {
				hints[string(chars[i-1:i+1])] = true
			}
		}
	}
	return hints
}

// Render once in rank order to enforce the exact existing admission budget.
// Only newly selected items may change display order. Restore keeps snapshot order.
func renderSelected(candidates []SnapshotItem, stable bool) (string, []uint, []SnapshotItem) {
	text, documents, kept := renderMemory(candidates)
	if !stable || len(kept) < 2 {
		return text, documents, kept
	}
	sort.SliceStable(kept, func(i, j int) bool {
		x, y := kept[i], kept[j]
		if x.Kind != y.Kind {
			return x.Kind < y.Kind
		}
		if x.MemoryGroupID != y.MemoryGroupID {
			return x.MemoryGroupID < y.MemoryGroupID
		}
		return x.MemoryID < y.MemoryID
	})
	return renderMemory(kept)
}

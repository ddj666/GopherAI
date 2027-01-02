package loop

import (
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/history"
	"GopherAI/internal/agent/task"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"

	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Each task owns a single contiguous prefix, measured after permission filtering.
// Unplanned reads use a distinct namespace keyed by the resolved turn ID.
func (p *planning) checkPage(r *executor.Request, id string) {
	ref, invalid := tool.ParseExpand(r.Arguments)
	if invalid.Status != "" {
		return
	} // The tool parser will report the original error.
	actual := "T" + strconv.FormatUint(uint64(ref.Value), 10)
	if id == "" {
		if ref.Offset == 0 {
			return
		}
		id = "direct:" + actual
	}
	prev, ok := p.pages[id]
	if !ok && ref.Offset == 0 {
		return
	}
	if !ok || !prev.Truncated || ref.Offset != prev.NextOffset || ref.Kind != history.Exact || actual != prev.TurnID {
		r.Reject = "续读必须使用同一任务上次返回的真实 turnId 和 nextOffset。"
	}
}
func (p *planning) advance(id string, r tool.Result) bool {
	if r.Status != "ok" || r.TextRange == nil || r.End <= r.Start || r.Truncated && r.NextOffset != r.End {
		return false
	}
	if id == "" {
		id = "direct:" + r.TurnID
	}
	if p.pages == nil {
		p.pages = map[string]tool.TextRange{}
	}
	prev, ok := p.pages[id]
	if (!ok && r.Start != 0) || (ok && (!prev.Truncated || r.TurnID != prev.TurnID || r.Start != prev.End)) {
		return false
	}
	p.pages[id] = *r.TextRange
	return true
}
func (p *planning) retainPages(next *chat.Plan) {
	for id := range p.pages {
		old, n := task.Find(p.current, id), task.Find(next, id)
		if old == nil || n == nil || old.Tool != n.Tool || old.Name != n.Name || !slices.Equal(old.RequiredFacts, n.RequiredFacts) || !slices.Equal(old.DependsOn, n.DependsOn) || !maps.Equal(old.InputFrom, n.InputFrom) || !task.Ready(next, n) {
			delete(p.pages, id)
			if n != nil && p.registry.Is(n.Tool, tool.HistoryPage) {
				n.Status = "blocked"
				n.SourceIDs = nil
			}
		}
	}
}
func (p *planning) partialHistory() string {
	var lines []string
	for _, id := range slices.Sorted(maps.Keys(p.pages)) {
		page := p.pages[id]
		if page.Truncated {
			lines = append(lines, fmt.Sprintf("历史轮次 %s 只读取了前 %d 个字符，剩余原文尚未核实。", page.TurnID, page.End))
		}
	}
	return strings.Join(lines, "\n")
}

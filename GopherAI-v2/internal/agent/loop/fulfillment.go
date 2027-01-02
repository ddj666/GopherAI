package loop

import (
	"GopherAI/internal/agent/task"
	"GopherAI/internal/agent/tool"
	"strings"
)

// Execution limits use attempts. Delivery depends on surviving outputs, including
// the original validated result of a request-local cache hit.
type fulfillmentState uint8

const (
	notAttempted fulfillmentState = iota
	failed
	partial
	verified
)

func (r toolRecord) usable() bool {
	return r.step != "" && usableResult(r.result)
}

func usableResult(v tool.Result) bool {
	if v.Status != "ok" {
		return false
	}
	if v.History != nil {
		for _, h := range v.History {
			if h.TurnID > 0 && strings.TrimSpace(h.Excerpt) != "" {
				return true
			}
		}
		return false
	}
	if v.TextRange != nil && (v.TurnID == "" || v.End <= v.Start) {
		return false
	}
	for _, s := range v.Data {
		if strings.TrimSpace(s) != "" {
			return true
		}
	}
	for _, s := range v.Outputs {
		if strings.TrimSpace(s) != "" {
			return true
		}
	}
	for _, d := range v.Documents {
		if d.DocumentID != 0 && strings.TrimSpace(d.Excerpt) != "" {
			return true
		}
	}
	return v.DerivedID != ""
}
func (p *planning) outcome(i tool.Intent, records []toolRecord) fulfillmentState {
	var attempts, hit, gap bool
	if i.Document == tool.Required {
		for _, ref := range p.candidates {
			if registered, ok := p.store.Source(ref.ID); ok && registered == ref && strings.TrimSpace(ref.Excerpt) != "" {
				hit = true
				break
			}
		}
		gap = !hit
	}
	history := i.History != tool.Required
	// A single successful target cannot satisfy another invocation of the same tool.
	type target struct{ name, key string }
	var results map[target]bool
	var rejected map[string]bool
	for _, r := range records {
		if r.result.Status == "out_of_scope" && r.result.ErrorCode == tool.SourceInvalidated {
			continue
		}
		attempts = attempts || r.result.Attempts > 0
		historical := p.registry.Historical(r.name)
		relevant := p.registry.Is(r.name, tool.Live) || i.Tools[r.name] == tool.Required
		usable := (historical || relevant) && r.usable()
		history = history || historical && usable
		if !relevant {
			continue
		}
		// An argument rejection does not leave a second phantom target after repair.
		if r.key == "" && r.result.Status == "invalid" {
			if rejected == nil {
				rejected = map[string]bool{}
			}
			rejected[r.name] = true
			continue
		}
		if usable {
			delete(rejected, r.name)
		}
		if results == nil {
			results = make(map[target]bool)
		}
		k := target{r.name, r.key}
		results[k] = results[k] || usable
	}
	gap = gap || !history || len(rejected) > 0
	for name, mode := range i.Tools {
		if mode != tool.Required {
			continue
		}
		found := false
		for k := range results {
			if k.name == name {
				found = true
				break
			}
		}
		gap = gap || !found
	}
	if p.current != nil {
		for _, t := range p.current.Tasks {
			if t.Status != "completed" {
				gap = true
			} else {
				hit = true
			}
		}
	}
	// The adapter validates declared targets. A declaration alone cannot supply data.
	if len(results) > 0 && len(p.reservation(records).Pending) > 0 {
		gap = true
	}
	for _, ok := range results {
		gap = gap || !ok
		hit = hit || ok
	}
	if !gap {
		return verified
	}
	if hit {
		return partial
	}
	if attempts {
		return failed
	}
	return notAttempted
}
func (p *planning) fulfilled(i tool.Intent, records []toolRecord) bool {
	return p.outcome(i, records) == verified
}

// Capture original, uncompressed payloads after reconciliation. The registry,
// not the assistant's message or call ID, determines the kind of evidence.
func (p *planning) payloads(records []toolRecord, invalid map[string]bool) []tool.Result {
	var out []tool.Result
	for _, r := range records {
		if !r.usable() || invalid[r.step] {
			continue
		}
		entry, ok := p.registry.Lookup(r.name)
		if !ok || entry.Unavailable != "" || entry.Contract.Partial == nil && entry.Contract.Category != tool.HistoryPage {
			continue
		}
		v := r.result
		active := len(r.tasks) == 0
		if p.current != nil {
			for _, id := range r.tasks {
				t := task.Find(p.current, id)
				if t != nil && t.Tool == r.name && (t.Status == "completed" || entry.Verbatim && task.Ready(p.current, t)) {
					active = true
					break
				}
			}
		}
		if !active {
			continue
		}
		if entry.Contract.Category == tool.HistoryPage {
			owner := ""
			if len(r.tasks) > 0 {
				owner = r.tasks[0]
			}
			if v.TextRange == nil {
				continue
			}
			if owner == "" {
				owner = "direct:" + v.TurnID
			}
			page, ok := p.pages[owner]
			if !ok || page.TurnID != v.TurnID || v.End > page.End {
				continue
			}
		}
		v.ToolName = r.name
		if v.OriginStepID == "" {
			continue
		}
		out = append(out, v)
	}
	return out
}

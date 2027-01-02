package loop

import (
	"GopherAI/internal/agent/task"
	"GopherAI/internal/domain/chat"
	"github.com/cloudwego/eino/schema"
	"strconv"
	"strings"
)

// Decide only after step publication and task reconciliation. Every break
// here still runs history, weather revocation and final prompt processing.
type completion struct {
	planReason                                 string
	timeout, satisfied, progress, limit, spent bool
}

func (d completion) reason() string {
	switch {
	case d.timeout:
		return "timeout"
	case d.planReason == "complete":
		return "plan_complete"
	case d.planReason != "":
		return d.planReason
	case d.satisfied:
		return "tool_satisfied"
	case !d.progress:
		return "no_progress"
	case d.limit:
		return "round_limit"
	case d.spent:
		return "budget_exhausted"
	default:
		return ""
	}
}

func (p *planning) refreshTasks(historyAllowed bool) (ready, complete bool, err error) {
	task.Refresh(p.current)
	if !historyAllowed {
		for i := range p.current.Tasks {
			t := &p.current.Tasks[i]
			if t.Status == "ready" && p.registry.Historical(t.Tool) {
				t.Status = "blocked"
			}
		}
	}
	if err := p.send("task_update"); err != nil {
		return false, false, err
	}
	ready, complete = false, true
	for _, t := range p.current.Tasks {
		ready = ready || t.Status == "ready"
		complete = complete && t.Status == "completed"
	}
	return ready, complete, nil
}

func (p *planning) reconcileRevocations(records []toolRecord, messages []*schema.Message, revoked map[string]bool) map[string]bool {
	invalid := p.invalidate(records, messages)
	// Only a newly invalidated dependency can undo the current completion.
	// Retired steps still need to be removed from the UI and prompt.
	if len(invalid) > 0 && p.current != nil && p.current.Reason == "complete" {
		p.current.Reason = "blocked"
	}
	for step := range revoked {
		invalid[step] = true
	}
	p.reservation(records) // Refresh presentation after revocations.
	return invalid
}

func (p *planning) remaining(missing bool) ([]chat.Citation, []string) {
	var partialSources []chat.Citation
	if missing {
		for _, ref := range p.candidates {
			if src, ok := p.store.Source(ref.ID); ok && src == ref && strings.TrimSpace(src.Excerpt) != "" {
				partialSources = append(partialSources, src)
				if len(partialSources) == 3 {
					break
				}
			}
		}
	}
	var pending []string
	if p.current != nil {
		for i, t := range p.current.Tasks {
			if t.Status != "completed" {
				pending = append(pending, strconv.Itoa(i+1))
			}
		}
	}
	return partialSources, pending
}

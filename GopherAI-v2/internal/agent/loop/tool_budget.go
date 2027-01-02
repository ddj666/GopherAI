package loop

import (
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/task"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"github.com/cloudwego/eino/schema"
	"slices"
	"strings"
)

func (p *planning) reservation(records []toolRecord) executor.Reservation {
	done := map[tool.TargetKey]bool{}
	for _, r := range records {
		if r.result.Status == "ok" || r.result.Attempts > 0 {
			done[tool.TargetKey{Tool: r.name, Key: r.key}] = true
		}
	}
	var pending []tool.TargetKey
	for _, d := range p.registry.Definitions() {
		entry, _ := p.registry.Lookup(d.Name)
		discover := entry.Contract.Targets
		if discover == nil {
			continue
		}
		var inputs []tool.Target
		for _, record := range records {
			if record.name == d.Name && record.result.Status != "out_of_scope" {
				inputs = append(inputs, record.targets...)
			}
		}
		ready := p.current == nil
		if p.current != nil {
			for _, t := range p.current.Tasks {
				if t.Tool != d.Name || !task.Ready(p.current, &t) {
					continue
				}
				if t.Status == "ready" {
					ready = true
				}
				for param, ref := range t.InputFrom {
					id, name, _ := strings.Cut(ref, ".")
					v := p.outputs[id][name]
					if _, ok := p.store.Get(v.id); ok && v.source != "" {
						source := v.source
						if entry.Contract.UseFactSource {
							source = v.id
						}
						inputs = append(inputs, tool.Target{Display: v.value, SourceRef: source, TaskID: t.ID, Parameter: param})
					}
				}
			}
		}
		targets := discover(p.question, inputs)
		if !ready {
			continue
		}
		for _, target := range targets {
			if target.TaskID != "" {
				if p.current == nil {
					continue
				}
				t := task.Find(p.current, target.TaskID)
				if t == nil || t.Status != "ready" {
					continue
				}
			}
			key := tool.TargetKey{Tool: d.Name, Key: target.Key}
			if key.Key != "" && !done[key] {
				pending = append(pending, key)
				done[key] = true
			}
		}
	}
	return executor.Reservation{Pending: pending, Ready: len(pending) > 0}
}

func (p *planning) coverage(total, missing int) (required, confirmed int) {
	if p.current == nil {
		return total, total - missing
	}
	for _, t := range p.current.Tasks {
		required += len(t.RequiredFacts)
		if t.Status == "completed" {
			confirmed += len(t.RequiredFacts)
		}
	}
	return
}

func (p *planning) invalidate(records []toolRecord, messages []*schema.Message) map[string]bool {
	p.reconcile()
	revoked := map[string]bool{}
	for i := range records {
		r := &records[i]
		if r.result.Status != "ok" {
			continue
		}
		if len(r.result.BindingIDs) > 0 {
			for j, id := range r.result.BindingIDs {
				f, valid := p.store.Get(id)
				if !valid && j < len(r.result.Data) {
					r.result.Data[j] = id + " " + string(f.State)
				}
			}
			r.setPayload(messages, toolPayload(r.result))
		}
		invalid := false
		if r.result.DerivedID != "" {
			_, ok := p.store.Get(r.result.DerivedID)
			invalid = !ok
		}
		if r.result.SourceRef != "" {
			_, ok := p.store.Source(r.result.SourceRef)
			invalid = invalid || !ok
		}
		for _, parent := range r.result.Parents {
			if _, ok := p.store.Get(parent); !ok {
				invalid = true
			}
		}
		if p.current != nil && r.result.SourceRef != "" {
			for _, id := range r.tasks {
				if t := task.Find(p.current, id); t == nil || t.Status != "completed" || !slices.Contains(t.SourceIDs, r.result.SourceRef) {
					invalid = true
				}
			}
		}
		if invalid {
			revoked[r.step] = true
			r.result = tool.Result{Status: "out_of_scope", Message: "前置证据已失效。"}
			r.setPayload(messages, toolPayload(r.result))
		}
	}
	return revoked
}

// Only return gaps from validated declarations. A gap is feedback, never
// a synthesized tool call. Keep the successful observation in its own step.
func (p *planning) reportGaps(records []toolRecord, messages []*schema.Message, round int) bool {
	var reservation executor.Reservation
	for i := len(records) - 1; i >= 0 && records[i].round == round; i-- {
		r := &records[i]
		if len(r.targets) == 0 || r.result.Status != "ok" {
			continue
		}
		if !reservation.Ready {
			reservation = p.reservation(records)
			if !reservation.Ready {
				return false
			}
		}
		if !reservation.Includes(r.name) {
			continue
		}
		r.result.Feedback(tool.MissingTarget)
		r.result.Message += " 声明的目标尚未全部执行，请核对已返回的结果。"
		r.setPayload(messages, toolPayload(r.result))
		return true
	}
	return false
}

// Reconcile before the next decision, not only before final rendering.
// Completed steps survive a replan only if Transfer retained their task.
func (p *planning) retire(previous *chat.Plan, records []toolRecord, messages []*schema.Message, revoked map[string]bool) {
	for _, t := range previous.Tasks {
		if t.Status != "completed" {
			continue
		}
		if next := task.Find(p.current, t.ID); next != nil && next.Status == "completed" {
			continue
		}
		for i := range records {
			r := &records[i]
			if !slices.Contains(r.tasks, t.ID) || r.result.Status != "ok" {
				continue
			}
			if slices.ContainsFunc(r.tasks, func(id string) bool { v := task.Find(p.current, id); return v != nil && v.Status == "completed" }) {
				continue
			}
			revoked[r.step] = true
			r.targets = nil
			r.state = ""
			r.result = tool.Result{Status: "out_of_scope", ErrorCode: tool.SourceInvalidated, Message: "该步骤的依赖已变更，请重新取得结果。"}
			r.setPayload(messages, toolPayload(r.result))
		}
	}
	for step := range p.invalidate(records, messages) {
		revoked[step] = true
	}
}

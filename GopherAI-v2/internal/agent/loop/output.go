package loop

import (
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/agent/task"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"encoding/json"

	"slices"
	"strconv"
	"strings"
)

type boundValue struct{ value, source, id string }

// A numbered requirement selects the document instead of naming a subject.
func (p *planning) matchesRequirement(req planner.Requirement, field, subject string, documentID uint) bool {
	if req.Field != field {
		return false
	}
	if req.Ordinal == 0 {
		return req.Subject == subject
	}
	return req.Ordinal <= len(p.documents) && p.documents[req.Ordinal-1] == documentID
}

func (p *planning) accept(b *evidence.Binding) bool {
	if b.RequestEvidence != "" && (!strings.Contains(p.directiveText(), b.RequestEvidence) || !strings.Contains(b.RequestEvidence, b.Field)) {
		return false
	}
	ref, ok := p.store.Source(b.Source)
	if !ok {
		return false
	}
	if p.current == nil {
		if p.files[ref.DocumentID] != nil {
			b.Slot = "#" + strconv.Itoa(slices.Index(p.documents, ref.DocumentID)+1) + "|" + b.Subject + "|" + b.Field
		}
		return b.TaskID == ""
	}
	t := task.Find(p.current, b.TaskID)
	if t == nil || !p.registry.Is(t.Tool, tool.Documents) || t.Status == "failed" || !task.Ready(p.current, t) || (!p.sources[t.ID][b.Source] && !(p.prior[b.Source] && t.Status == "ready")) {
		return false
	}
	for _, raw := range t.RequiredFacts {
		req, err := planner.ParseFactRequirement(raw)
		if err != nil || !p.matchesRequirement(req, b.Field, b.Subject, ref.DocumentID) {
			continue
		}
		if req.Ordinal > 0 && b.Subject == req.Subject {
			b.Subject = ""
		}
		b.Slot = raw
		return true
	}
	return false
}
func (p *planning) bindInputs(t chat.Task, entry tool.Entry, args map[string]json.RawMessage) bool {
	for key, origin := range t.InputFrom {
		id, name, _ := strings.Cut(origin, ".")
		input, ok := p.outputs[id][name]
		if ok && input.value == "" {
			return false
		}
		var v string
		if !ok { // exact membership for outputs with multiple hits
			if json.Unmarshal(args[key], &v) != nil || v == "" {
				return false
			}
			if entry.Contract.Inputs[key] == "turn" {
				v = strings.TrimPrefix(strings.TrimPrefix(v, "T"), "t")
			}
			input, ok = p.outputs[id][name+":"+v]
			if !ok {
				return false
			}
		}
		if input.id != "" {
			if f, valid := p.store.Get(input.id); !valid || !f.SupportsUse(p.directiveText()) {
				return false
			}
		}
		if match := entry.Contract.MatchSource; match != nil {
			if input.id == "" || !match(args, key, input.id) {
				return false
			}
			continue
		}
		if json.Unmarshal(args[key], &v) != nil {
			return false
		}
		if entry.Contract.Inputs[key] == "turn" {
			v = strings.TrimPrefix(strings.TrimPrefix(v, "T"), "t")
			args[key], _ = json.Marshal("T" + v)
		}
		if v != input.value {
			return false
		}
		if input.source != "" && entry.Contract.SourceParameter != "" {
			var source string
			param := entry.Contract.SourceParameter
			if json.Unmarshal(args[param], &source) != nil {
				return false
			}
			if entry.Contract.UseFactSource && input.id != "" {
				if source != input.source && source != input.id {
					return false
				}
				args[param], _ = json.Marshal(input.id)
			} else if source != input.source {
				return false
			}
		}
	}
	return true
}

func (p *planning) observeBatch(batch executor.Batch) bool {
	items := batch.Items
	made := false
	for i := range items {
		item := &items[i]
		if item.Reject != "" || item.Control != nil {
			continue
		}
		r := &item.Result
		if item.Entry.Contract.Category == tool.Documents {
			p.noteFiles(item.Call, *r)
		}
		if r.Status == "ok" {
			for _, ref := range r.Documents {
				if p.store.Add(ref) {
					p.candidates = append(p.candidates, ref)
					made = true
				}
				if registered, ok := p.store.Source(ref.ID); ok && registered == ref {
					for _, id := range item.Tasks {
						if p.sources[id] == nil {
							p.sources[id] = map[string]bool{}
						}
						p.sources[id][ref.ID] = true
					}
				}
			}
			var fid string
			if key := item.Entry.Contract.DerivedOutput; key != "" {
				id := ""
				if len(item.Tasks) > 0 {
					id = item.Tasks[0]
				}
				f, err := p.store.DeriveAt(p.directiveText(), r.OriginStepID, id, item.Call.Input, r.Outputs[key], r.Outputs["unit"], r.Parents)
				if err != nil {
					*r = tool.Result{Status: "out_of_scope", Message: "前置结果已失效。"}
				} else {
					fid = f.ID
					r.DerivedID = fid
					r.Data = append(slices.Clone(r.Data), "sourceId="+fid)
				}
			}
			for _, id := range item.Tasks {
				if p.outputs[id] == nil {
					p.outputs[id] = map[string]boundValue{}
				}
				out := p.outputs[id]
				for k, v := range r.Outputs {
					if item.Entry.Contract.Outputs[k] != "" && v != "" {
						if old, exists := out[k]; exists && old.value != v {
							out[k] = boundValue{}
							continue
						}
						out[k] = boundValue{v, r.SourceRef, fid}
					}
				}
				for _, h := range r.History {
					if h.TurnID > 0 && h.Excerpt != "" {
						v := strconv.FormatUint(uint64(h.TurnID), 10)
						out["turnId:"+v] = boundValue{value: v}
					}
				}

			}
		}
		if p.observeTask(*item, batch.TimedOut) {
			made = true
		}
	}
	p.reconcile()
	return made
}
func (p *planning) reconcile() {
	p.store.Refresh()
	if p.current == nil {
		return
	}
	facts := p.store.Snapshot()
	question := p.directiveText()
	for i := range p.current.Tasks {
		t := &p.current.Tasks[i]
		if !p.registry.Is(t.Tool, tool.Documents) || t.Status == "failed" {
			continue
		}
		// Required fields, not the number of hits, determine completion.
		t.SourceIDs = nil
		outputs := map[string]boundValue{}
		p.outputs[t.ID] = outputs
		complete := true
		for _, raw := range t.RequiredFacts {
			req, _ := planner.ParseFactRequirement(raw)
			found := false
			for _, f := range facts {
				if f.TaskID != t.ID || f.Slot != raw || !f.SupportsUse(question) || !p.sources[t.ID][f.Source] {
					continue
				}
				ref, ok := p.store.Source(f.Source)
				if !ok || !p.matchesRequirement(req, f.Field, f.Subject, ref.DocumentID) {
					continue
				}
				found = true
				for alias, spec := range t.Outputs {
					if spec.Field == raw && spec.Kind == f.Kind {
						outputs[alias] = boundValue{f.Value, f.Source, f.ID}
					}
				}
				if !slices.Contains(t.SourceIDs, f.Source) {
					t.SourceIDs = append(t.SourceIDs, f.Source)
				}
			}
			if !found {
				complete = false
			}
		}
		if complete && len(outputs) == len(t.Outputs) && task.Ready(p.current, t) {
			t.Status = "completed"
		} else {
			t.Status = "blocked"
		}
	}
	for range p.current.Tasks {
		changed := false
		for i := range p.current.Tasks {
			t := &p.current.Tasks[i]
			if t.Status == "completed" && !task.Ready(p.current, t) {
				t.Status = "blocked"
				t.SourceIDs = nil
				delete(p.outputs, t.ID)
				p.store.Revoke(t.ID)
				changed = true
			}
		}
		if !changed {
			break
		}
	}
}

package loop

import (
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/agent/task"
	"GopherAI/internal/domain/chat"
	"regexp"
	"slices"
	"strings"
)

var feeQuestion = regexp.MustCompile(`报名费|收费|免费报名`)
var timeQuestion = regexp.MustCompile(`开场|几点|开始时间|何时开始|和时间`)
var checkinQuestion = regexp.MustCompile(`签到时间|签到时刻|签到是?几点|几点.{0,5}签到|何时签到|什么时候签到`)
var metroQuestion = regexp.MustCompile(`最近的?地铁站`)
var hostQuestion = regexp.MustCompile(`举办城市|活动城市`)
var venueQuestion = regexp.MustCompile(`地点|场馆|在哪|哪里`)

func (p *planning) valid(ref chat.Citation) bool {
	if ref.ID == "" || strings.TrimSpace(ref.Excerpt) == "" || !slices.Contains(p.documents, ref.DocumentID) {
		return false
	}
	if p.resolve == nil {
		return true
	}
	original := p.resolve(ref.ID)
	return original != nil && *original == ref
}

func (p *planning) collect(item executor.Item) bool {
	if item.Name != "search_document" || item.Result.Status != "ok" || item.Reject != "" || item.Control != nil {
		return false
	}
	n := len(p.candidates)
	for _, ref := range item.Result.Documents {
		if !p.valid(ref) {
			continue
		}
		if !slices.ContainsFunc(p.candidates, func(old chat.Citation) bool { return old.ID == ref.ID }) {
			p.candidates = append(p.candidates, ref)
		}
	}
	return len(p.candidates) != n
}

func (p *planning) resolveField(r planner.Requirement, set map[string]bool) planner.FactEvidence {
	f := planner.FactEvidence{Requirement: r, Status: planner.Missing}
	refs := p.candidates
	if p.resolve != nil || r.Ordinal > 0 {
		if r.Ordinal > len(p.documents) {
			return f
		}
		refs = nil
		for _, ref := range p.candidates {
			if p.valid(ref) && (r.Ordinal == 0 || ref.DocumentID == p.documents[r.Ordinal-1]) {
				refs = append(refs, ref)
			}
		}
	}
	if v, ok := planner.ResolveSchedule(r, refs, set); ok {
		return v
	}
	if r.Field == "报名费用" {
		fee := planner.ResolveFee(r, refs, set)
		f.Text = fee.Text
		if fee.Ref.ID != "" {
			f.Sources = []chat.Citation{fee.Ref}
		}
		switch {
		case fee.Conflict:
			f.Status = planner.Conflict
		case fee.Withdrawn:
			f.Status = planner.Withdrawn
		case fee.Value != "":
			f.Status = planner.Confirmed
			f.Value = fee.Value
		}
		return f
	}
	for _, ref := range refs {
		text := matchFactEvidence(r, ref, p.documents, set)
		if text == "" {
			continue
		}
		f.Status = planner.Confirmed
		f.Text = text
		f.Value = text
		f.Sources = []chat.Citation{ref}
		break
	}
	return f
}

func (p *planning) refreshFacts() {
	names := planner.ExtractSubjects(p.question)
	name := ""
	if len(names) == 1 {
		name = names[0]
	}
	p.facts = FactSnapshot{Subject: name}
	set := map[string]bool{}
	if p.current != nil {
		set = subjects(p.current)
	}
	for _, subject := range names {
		set[subject] = true
	}
	used := map[string]bool{}
	if p.current != nil {
		for i := range p.current.Tasks {
			t := &p.current.Tasks[i]
			if t.Tool != "search_document" {
				continue
			}
			for _, raw := range t.RequiredFacts {
				r, err := planner.ParseFactRequirement(raw)
				if err != nil {
					continue
				}
				r = p.scoped(r)
				used[r.Field] = true
				p.facts.put(t.ID, p.resolveField(r, set))
			}
		}
	}
	if len(p.candidates) > 0 {
		for _, field := range []struct {
			name    string
			pattern *regexp.Regexp
		}{{"报名费用", feeQuestion}, {"开场时间", timeQuestion}, {"活动地点", venueQuestion}, {"签到时间", checkinQuestion}, {"最近地铁站", metroQuestion}, {"举办城市", hostQuestion}} {
			// A check-in desk is not necessarily the event venue. A generic
			// "where" follow-up must not promote the first desk to a verified venue.
			if field.name == "活动地点" && strings.Contains(p.question, "签到地点") &&
				!strings.Contains(p.question, "活动地点") && !strings.Contains(p.question, "举办地点") && !strings.Contains(p.question, "场馆") {
				continue
			}
			if field.name == "开场时间" && checkinQuestion.MatchString(p.question) && !strings.Contains(p.question, "开场") && !strings.Contains(p.question, "开始") {
				continue
			}
			if !used[field.name] && field.pattern.MatchString(p.question) {
				// Without explicit plan fields, compare prices within each requested venue.
				if len(names) > 1 {
					for _, subject := range names {
						p.facts.put("", p.resolveField(planner.Requirement{Subject: subject, Field: field.name}, set))
					}
					continue
				}
				p.facts.put("", p.resolveField(planner.Requirement{Subject: name, Field: field.name}, set))
			}
		}
	}
	if p.current == nil {
		return
	}
	// Rebuild all previously attempted bindings from this batch's final snapshot.
	for i := range p.current.Tasks {
		t := &p.current.Tasks[i]
		if t.Tool != "search_document" || len(p.candidates) == 0 && p.evidence[t.ID] == nil {
			continue
		}
		attempted := p.evidence[t.ID] != nil
		t.SourceIDs = nil
		p.evidence[t.ID] = map[string]factEvidence{}
		p.observed[t.ID] = ""
		for _, raw := range t.RequiredFacts {
			req, _ := planner.ParseFactRequirement(raw)
			r := p.scoped(req)
			f := p.facts.fields[factKey{t.ID, r}]
			if f.Status != planner.Confirmed {
				continue
			}
			ref := f.Sources[0]
			p.evidence[t.ID][raw] = factEvidence{value: f.Value, text: f.Text, field: r.Field, subject: r.Subject, ref: ref}
			p.observed[t.ID] += "\n" + f.Text
			for _, src := range f.Sources {
				if !slices.Contains(t.SourceIDs, src.ID) {
					t.SourceIDs = append(t.SourceIDs, src.ID)
				}
			}
		}
		if !attempted && len(p.evidence[t.ID]) == 0 {
			delete(p.evidence, t.ID)
			continue
		}
		if len(p.evidence[t.ID]) == len(t.RequiredFacts) {
			t.Status = "completed"
		} else if t.Status != "failed" {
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
				delete(p.evidence, t.ID)
				delete(p.turns, t.ID)
				delete(p.observed, t.ID)
				changed = true
			}
		}
		if !changed {
			break
		}
	}
}

func (p *planning) observeBatch(items []executor.Item) bool {
	changed := false
	for _, item := range items {
		changed = p.collect(item) || changed
		changed = p.observeTask(item) || changed
	}
	if p.current == nil {
		p.facts = DocumentFacts(p.question, p.candidates)
	} else {
		p.refreshFacts()
	}
	return changed
}

// DocumentFacts projects an already authorized set for a direct question.
func DocumentFacts(q string, refs []chat.Citation) FactSnapshot {
	p := planning{question: q, candidates: refs}
	p.refreshFacts()
	return p.facts
}

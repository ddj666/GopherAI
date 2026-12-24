package loop

import (
	"GopherAI/internal/agent/planner"
	"slices"
	"strings"
)

type factKey struct {
	taskID string
	req    planner.Requirement
}

// Entries returns a detached copy in task and requirement order, including
// different owners of the same field. A blank TaskID denotes a direct question.
type FactEntry struct {
	TaskID string
	planner.FactEvidence
}

func (s FactSnapshot) Entries() []FactEntry {
	out := make([]FactEntry, 0, len(s.order))
	for _, k := range s.order {
		f := s.fields[k]
		f.Sources = slices.Clone(f.Sources)
		out = append(out, FactEntry{k.taskID, f})
	}
	return out
}

// Immutable to callers. Only the loop writes facts, after executor workers return.
type FactSnapshot struct {
	fields  map[factKey]planner.FactEvidence
	order   []factKey
	Subject string
}

func (s *FactSnapshot) put(id string, f planner.FactEvidence) {
	if s.fields == nil {
		s.fields = make(map[factKey]planner.FactEvidence)
	}
	k := factKey{id, f.Requirement}
	if _, ok := s.fields[k]; !ok {
		s.order = append(s.order, k)
	}
	s.fields[k] = f
}
func (s FactSnapshot) Clone() FactSnapshot {
	out := FactSnapshot{Subject: s.Subject}
	for _, k := range s.order {
		f := s.fields[k]
		f.Sources = slices.Clone(f.Sources)
		out.put(k.taskID, f)
	}
	return out
}
func (s FactSnapshot) Find(field string) (planner.FactEvidence, bool) {
	var found planner.FactEvidence
	for _, k := range s.order {
		if k.req.Field != field {
			continue
		}
		if found.Status != "" {
			return planner.FactEvidence{}, false
		}
		found = s.fields[k]
	}
	found.Sources = slices.Clone(found.Sources)
	return found, found.Status != ""
}
func (s FactSnapshot) hint() string {
	var b strings.Builder
	for _, k := range s.order {
		f := s.fields[k]
		if b.Len() > 1800 {
			break
		}
		if f.Status == planner.Missing {
			b.WriteString("\n" + k.taskID + " 缺失：" + k.req.Subject + k.req.Field)
			continue
		}
		if f.Status == planner.Withdrawn {
			b.WriteString("\n" + k.taskID + " 已撤销，当前值缺失：" + k.req.Subject + k.req.Field)
			for _, ref := range f.Sources {
				b.WriteString("[" + ref.ID + "]")
			}
			continue
		}
		v := []rune(f.Value)
		b.WriteString("\n" + k.taskID + " " + k.req.Subject + " " + k.req.Field + " " + string(f.Status) + " " + string(v[:min(len(v), 60)]))
		for _, ref := range f.Sources {
			b.WriteString("[" + ref.ID + "]")
		}
	}
	return b.String()
}

package loop

import (
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/domain/chat"
	"GopherAI/internal/tools/weather"
	"strconv"
	"strings"
)

type factEvidence struct {
	text, field, subject, value string
	ref                         chat.Citation
}

func matchesSubject(subject string, ref chat.Citation, ids []uint) bool {
	r, err := planner.ParseFactRequirement(subject + "|字段")
	return err == nil && r.Ordinal > 0 && r.Ordinal <= len(ids) && ids[r.Ordinal-1] == ref.DocumentID
}

// Planned names supplement structured subjects extracted from the document.
func subjects(plan *chat.Plan) map[string]bool {
	set := map[string]bool{}
	for _, t := range plan.Tasks {
		if t.Tool != "search_document" {
			continue
		}
		for _, raw := range t.RequiredFacts {
			r, err := planner.ParseFactRequirement(raw)
			if err == nil && r.Ordinal == 0 && r.Subject != "" {
				set[r.Subject] = true
			}
		}
	}
	return set
}

func matchFactEvidence(r planner.Requirement, ref chat.Citation, ids []uint, set map[string]bool) string {
	if r.Ordinal != 0 && !matchesSubject("#"+strconv.Itoa(r.Ordinal), ref, ids) {
		return ""
	}
	for _, part := range planner.LocalFacts(ref, set) {
		if !part.Matches(r) {
			continue
		}
		if supportsFact(r.Field, part.Text) || planner.NormalizeFactField(ref.Heading) == r.Field && supportsFact(r.Field, ref.Heading+"："+part.Text) {
			return part.Text
		}
	}
	return ""
}

func (p *planning) scoped(r planner.Requirement) planner.Requirement {
	if name := planner.SingleSession(p.question); name != "" && (r.Subject == "" || r.Ordinal != 0) {
		r.Subject = name
	}
	return r
}

// Recheck old evidence when replanning introduces another possible owner.
func (p *planning) transferable(next *chat.Plan) *chat.Plan {
	old := p.current.Copy()
	if old == nil {
		return nil
	}
	set := subjects(next)
	if name := planner.SingleSession(p.question); name != "" {
		set[name] = true
	}
	for i, t := range old.Tasks {
		if t.Tool != "search_document" || t.Status != "completed" {
			continue
		}
		for _, raw := range t.RequiredFacts {
			r, _ := planner.ParseFactRequirement(raw)
			r = p.scoped(r)
			e := p.evidence[t.ID][raw]
			f := p.resolveField(r, set)
			if e.text == "" || e.subject != r.Subject || f.Status != planner.Confirmed || f.Text != e.text || f.Sources[0].ID != e.ref.ID {
				old.Tasks[i].Status = "pending"
				old.Tasks[i].SourceIDs = nil
				break
			}
		}
	}
	return old
}

func (p *planning) cityEvidenceForTask(id, city, source string, target *chat.Task) bool {
	for _, e := range p.evidence[id] {
		if target != nil && len(target.RequiredFacts) == 1 {
			r, err := planner.ParseFactRequirement(target.RequiredFacts[0])
			if err != nil || r.Subject != "" && r.Subject != e.subject {
				continue
			}
		}
		if source == "" || e.ref.ID != source || !planner.LocationField(e.field) {
			continue
		}
		if e.field == "举办城市" && e.value != "" && strings.TrimSuffix(city, "市") != e.value {
			continue
		}
		if !p.valid(e.ref) {
			continue
		}
		local := e.ref
		local.Excerpt = e.text
		if weather.VerifySource(city, source, e.field+"天气", nil, &local).Status == "" && (p.question == "" || weather.VerifySource(city, source, p.question, nil, &local).Status == "") {
			return true
		}
	}
	return false
}

func documentOrder(ids []uint) string {
	if len(ids) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("本轮资料序号与 documentId 对应关系（与引用 D 编号无关）：")
	for i, id := range ids {
		b.WriteString("#" + strconv.Itoa(i+1) + "=" + strconv.FormatUint(uint64(id), 10) + " ")
	}
	return b.String()
}

// An explicit multi-object comparison cannot be satisfied by a global field hit.
func (p *planning) comparison() bool {
	q := p.question
	if !(strings.Contains(q, "比较") || strings.Contains(q, "对比") || strings.Contains(q, "分别") && (strings.Contains(q, "列出") || strings.Contains(q, "各自"))) {
		return false
	}
	for _, marker := range []string{"两场", "两份", "两个", "两地", "各自", "多场", "多份", "多个", "各地", "各场", "、", "和", "与"} {
		if strings.Contains(q, marker) {
			return true
		}
	}
	return false
}

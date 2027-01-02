package loop

import (
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/planner"
	"GopherAI/internal/agent/tool"
	"slices"
	"strconv"
	"strings"
)

// Requirements are monotone over a request. Hits are recomputed from live facts,
// never accumulated from a tool status or the number of snippets.
type fileCoverage struct {
	fields    map[string]bool
	attempted bool
	summary   string
}

func requestedFiles(req Request) map[uint]*fileCoverage {
	if !req.Route.NeedsFileCoverage(len(req.DocumentIDs)) {
		return nil
	}
	out := map[uint]*fileCoverage{}
	for _, id := range req.DocumentIDs {
		out[id] = &fileCoverage{}
	}
	return out
}
func (p *planning) noteFiles(c tool.Call, r tool.Result) {
	if r.Status == "out_of_scope" || r.Status == "invalid" || len(c.RequiredFields) == 0 && len(p.files) == 0 {
		return
	}
	ids := c.DocumentIDs
	if len(ids) == 0 {
		ids = p.documents
	}
	for _, id := range ids {
		if !slices.Contains(p.documents, id) {
			continue
		}
		if p.files == nil {
			p.files = make(map[uint]*fileCoverage)
		}
		f := p.files[id]
		if f == nil {
			if len(c.RequiredFields) == 0 {
				continue
			}
			f = &fileCoverage{}
			p.files[id] = f
		}
		f.attempted = f.attempted || r.Attempts > 0 || r.Status == "ok"
		if len(c.RequiredFields) > 0 && f.fields == nil {
			f.fields = map[string]bool{}
		}
		for _, label := range c.RequiredFields {
			f.fields[label] = true
		}
	}
}

// Never expand an existing file scope from a late model declaration.
func (p *planning) declareFields(fields []string) bool {
	changed := false
	for _, f := range p.files {
		if f.fields == nil {
			f.fields = map[string]bool{}
		}
		for _, k := range fields {
			changed = changed || !f.fields[k]
			f.fields[k] = true
		}
	}
	return changed
}
func (p *planning) bindSummaries(ids []string) (tool.Result, bool) {
	pending := map[uint]string{}
	for _, id := range ids {
		ref, ok := p.store.Source(id)
		if !ok || p.files[ref.DocumentID] == nil || len(p.files[ref.DocumentID].fields) > 0 || strings.TrimSpace(ref.Excerpt) == "" {
			return tool.Invalid(tool.AmbiguousEvidence, "摘要必须逐份引用本轮资料，不能替代指定字段。"), false
		}
		pending[ref.DocumentID] = id
	}
	changed := false
	for id, ref := range pending {
		changed = changed || p.files[id].summary == ""
		p.files[id].summary = ref
	}
	return tool.Result{Status: "ok", Message: "已登记摘要来源。"}, changed
}
func (p *planning) fileGaps() (int, []string) {
	if len(p.files) == 0 {
		return 0, nil
	}
	// Distinct subjects cannot fill each other's missing fields.
	names := map[uint]string{}
	for _, ref := range p.candidates {
		if src, ok := p.store.Source(ref.ID); ok && src == ref {
			names[ref.DocumentID] = src.FileName
		}
	}
	verified := map[uint]map[string]map[string]bool{}
	question := p.directiveText()
	for _, f := range p.store.Snapshot() {
		if f.State != evidence.Confirmed || !f.SupportsUse(question) {
			continue
		}
		ref, live := p.store.Source(f.Source)
		if !live || p.files[ref.DocumentID] == nil {
			continue
		}
		if need := p.files[ref.DocumentID]; len(need.fields) > 0 && !need.fields[f.Field] {
			continue
		}
		if verified[ref.DocumentID] == nil {
			verified[ref.DocumentID] = map[string]map[string]bool{}
		}
		group := verified[ref.DocumentID]
		if group[f.Subject] == nil {
			group[f.Subject] = map[string]bool{}
		}
		group[f.Subject][f.Field] = true
	}
	var missing []string
	for i, id := range p.documents {
		need := p.files[id]
		if need == nil {
			continue
		}
		label := "#" + strconv.Itoa(i+1)
		var fields []string
		for field := range need.fields {
			groups := verified[id]
			if len(groups) == 0 || missingField(groups, field) {
				fields = append(fields, coverageLabel(field))
			}
		}
		if len(need.fields) == 0 {
			if ref, ok := p.store.Source(need.summary); need.summary != "" && ok && ref.DocumentID == id && len(verified[id]) == 0 {
				continue
			}
			if !need.attempted {
				label += " 未查询"
			} else {
				label += " 未声明核对字段"
			}
		} else if len(fields) == 0 {
			continue
		} else {
			slices.Sort(fields)
			label += " " + strings.Join(fields, "、")
			if !need.attempted {
				label += "（未查询）"
			}
		}
		if name := names[id]; name != "" {
			label += "（" + coverageLabel(name) + "）"
		}
		missing = append(missing, label)
	}
	return len(p.files), missing
}
func (p *planning) planFileRequirements() {
	if p.current == nil {
		return
	}
	for _, t := range p.current.Tasks {
		if !p.registry.Is(t.Tool, tool.Documents) {
			continue
		}
		for _, raw := range t.RequiredFacts {
			r, e := planner.ParseFactRequirement(raw)
			if e == nil && r.Ordinal > 0 && r.Ordinal <= len(p.documents) {
				p.noteFiles(tool.Call{DocumentIDs: []uint{p.documents[r.Ordinal-1]}, RequiredFields: []string{r.Field}}, tool.Result{})
			}
		}
	}
}

func missingField(groups map[string]map[string]bool, field string) bool {
	for _, g := range groups {
		if !g[field] {
			return true
		}
	}
	return false
}

// Labels originate in tool arguments or uploaded file names. Display
// Markdown punctuation as literal text, never as an active citation.
func coverageLabel(s string) string {
	if strings.ContainsAny(s, "[]()（）【】〔〕*~_<>\\\x60|\r\n") {
		return "\x60" + strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "\x60", "ˋ") + "\x60"
	}
	return s
}

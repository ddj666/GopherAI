package citation

import (
	"GopherAI/internal/domain/chat"

	"regexp"
	"slices"
	"strconv"
	"strings"
)

const sourcePrefix = `(?:来源[ \t]*[:：][ \t]*)?`

var citationPattern = regexp.MustCompile(`[\[【［〔][ \t]*` + sourcePrefix + `D[0-9]+[ \t]*[\]】］〕]`)

type position struct {
	documentID uint
	sectionID  uint
	startLine  int
	endLine    int
	excerpt    string
}

type binding struct {
	key     string
	matches func(string, string) bool
	ref     string
}

type Registry struct {
	retainUnknown bool
	excerpts      map[string][]string
	literals      map[string]map[string]bool
	allowed       []uint
	references    []chat.Citation
	byPosition    map[position]int
	bindings      []binding
	named         map[string]string
	round         map[string]string
}

func New(allowed []uint) *Registry {
	return &Registry{allowed: slices.Clone(allowed)}
}

// ForValidation is a read-only view used between model generation and
// source verification. Preserve unresolved IDs until their claims are checked.
// The final delivery scanner continues to remove unknown labels.
func (d *Registry) ForValidation() *Registry {
	if len(d.references) == 0 {
		return d
	}
	view := *d
	view.retainUnknown = true
	return &view
}

func (d *Registry) Add(ref chat.Citation) chat.Citation {
	key := position{documentID: ref.DocumentID, sectionID: ref.SectionID, excerpt: ref.Excerpt}
	if ref.SectionID == 0 {
		key.startLine, key.endLine = ref.StartLine, ref.EndLine
	}
	if index, exists := d.byPosition[key]; exists {
		return d.references[index]
	}
	ref.ID = "D" + strconv.Itoa(len(d.references)+1)
	if d.byPosition == nil {
		d.byPosition = make(map[position]int)
	}
	d.byPosition[key] = len(d.references)
	d.references = append(d.references, ref)
	// 文件名只是附加校验，仍然只允许本轮已检索的编号。
	if slices.Contains(d.allowed, ref.DocumentID) {
		d.indexLiterals(ref.Excerpt)
		d.indexJSON(ref)
		if d.named == nil {
			d.named = make(map[string]string)
			d.round = make(map[string]string)
		}
		// Only bind exact round labels known to this request. Ordinary
		// parentheses, including unknown train and product codes, stay literal.
		d.round["（"+ref.ID+"）"] = "[" + ref.ID + "]"
		if ref.FileName != "" && !strings.ContainsAny(ref.FileName, "[]【】［］〔〕") {
			d.named["["+ref.FileName+" "+ref.ID+"]"] = "[" + ref.ID + "]"
		}
	}
	return ref
}

func (d *Registry) HasDocuments() bool { return len(d.references) > 0 }

func (d *Registry) DocumentIDs() []uint {
	ids := make([]uint, 0, len(d.references))
	for _, ref := range d.references {
		ids = append(ids, ref.DocumentID)
	}
	return ids
}

func (d *Registry) RecordBinding(key, ref string) {
	d.BindMatch(func(k, text string) bool { return strings.Contains(text, k) })(key, ref)
}

// BindMatch lets an adapter define the exact mention of a verified source.
func (d *Registry) BindMatch(matches func(string, string) bool) func(string, string) {
	return func(key, ref string) {
		if key != "" && matches != nil && d.Resolve(ref) != nil {
			d.bindings = append(d.bindings, binding{key, matches, ref})
		}
	}
}

// RetainBindings removes invalidated associations, not the underlying document references.
func (d *Registry) RetainBindings(allowed func(string, string) bool) {
	d.bindings = slices.DeleteFunc(d.bindings, func(s binding) bool { return !allowed(s.key, s.ref) })
}
func citationID(marker string) string {
	return strings.TrimRight(marker[strings.IndexByte(marker, 'D'):], "]】］〕 \t")
}

func (d *Registry) Resolve(id string) *chat.Citation {
	for i := range d.references {
		ref := &d.references[i]
		if ref.ID == id && slices.Contains(d.allowed, ref.DocumentID) {
			return ref
		}
	}
	return nil
}

func (d *Registry) Sources(answer string) []chat.Citation {
	if len(d.references) == 0 {
		return nil
	}
	var citations []chat.Citation
	seen := make(map[string]bool)
	add := func(id string) {
		if ref := d.Resolve(id); ref != nil && !seen[id] {
			citations = append(citations, *ref)
			seen[id] = true
		}
	}
	// Resolve only retained fragments. An ID may be both data in one
	// excerpt and an actual reference later in the same answer.
	d.fragments(answer, func(part string, ids []string) {
		if len(ids) > 0 {
			for _, id := range ids {
				add(id)
			}
			return
		}
		scanMarkers(part, add)
		for _, assoc := range d.bindings {
			if assoc.matches(assoc.key, part) {
				add(assoc.ref)
			}
		}
	})
	return citations
}

// Literal document identifiers can coincide with source labels. Do not copy
// the excerpt into the prompt a second time or change unrelated requests.
func (d *Registry) HasLiteralID() bool { return len(d.literals) > 0 }

// DocumentMarkers returns only the opaque labels of in-scope passages.
// A label alone is never evidence for a claim.
func (d *Registry) DocumentMarkers() []string {
	var markers []string
	for _, ref := range d.references {
		if slices.Contains(d.allowed, ref.DocumentID) {
			markers = append(markers, "["+ref.ID+"]")
		}
	}
	return markers
}

// HasExactExcerpt performs no normalization within a structured value.
func (d *Registry) HasExactExcerpt(raw string) bool {
	raw = strings.TrimSpace(raw)
	for _, r := range d.references {
		if strings.TrimSpace(r.Excerpt) == raw && slices.Contains(d.allowed, r.DocumentID) {
			return true
		}
	}
	return false
}

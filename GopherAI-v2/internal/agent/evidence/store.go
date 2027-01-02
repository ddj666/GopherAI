// Package evidence keeps provenance for one execution. Only the loop mutates
// Store, before dispatch or after all workers in the batch have returned.
package evidence

import (
	"GopherAI/internal/domain/chat"
	"errors"

	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Status string

const (
	Candidate   Status = "candidate"
	Confirmed   Status = "confirmed"
	Conflict    Status = "conflict"
	Missing     Status = "missing"
	Withdrawn   Status = "withdrawn"
	Invalidated Status = "invalidated"
	Derived     Status = "derived"
)

type Binding struct {
	// Slot is assigned by the planner, never read from a tool argument.
	Slot            string `json:"-"`
	TaskID          string `json:"taskId,omitempty"`
	Subject         string `json:"subject,omitempty"`
	RequestEvidence string `json:"requestEvidence,omitempty"`
	SourceField     string `json:"sourceField,omitempty"`
	FieldEvidence   string `json:"fieldEvidence,omitempty"`
	Field           string `json:"field"`
	Kind            string `json:"type"`
	Value           string `json:"value"`
	Unit            string `json:"unit,omitempty"`
	Source          string `json:"sourceId"`
	Excerpt         string `json:"excerpt,omitempty"`
	SubjectEvidence string `json:"subjectEvidence,omitempty"`
	ValueEvidence   string `json:"valueEvidence,omitempty"`
}
type Fact struct {
	OriginStepID string `json:"-"`
	Location     Location
	Binding
	ID      string
	State   Status
	Parents []string
}
type Store struct {
	ids     []uint
	resolve func(string) *chat.Citation
	sources map[string]chat.Citation
	facts   []Fact
}

func New(ids []uint, resolve func(string) *chat.Citation) *Store {
	return &Store{ids: slices.Clone(ids), resolve: resolve, sources: map[string]chat.Citation{}}
}
func (s *Store) valid(ref chat.Citation) bool {
	if s.resolve == nil || ref.ID == "" || ref.DocumentID == 0 || !slices.Contains(s.ids, ref.DocumentID) {
		return false
	}
	p := s.resolve(ref.ID)
	return p != nil && p.ID == ref.ID && p.DocumentID == ref.DocumentID && p.SectionID == ref.SectionID && p.StartLine == ref.StartLine && p.EndLine == ref.EndLine && p.FileName == ref.FileName && p.Heading == ref.Heading && p.Excerpt == ref.Excerpt
}
func (s *Store) Add(ref chat.Citation) bool {
	if !s.valid(ref) {
		return false
	}
	if _, ok := s.sources[ref.ID]; ok {
		return false
	}
	s.sources[ref.ID] = ref
	return true
}
func (s *Store) Source(id string) (chat.Citation, bool) {
	r, ok := s.sources[id]
	return r, ok && s.valid(r)
}

var ErrIncompleteNumber = errors.New("数值或单位未完整出现在摘录中")
var ErrInvalid = errors.New("资料编号、原文、值或单位未通过核对")

// LiteralField is a source label. Field may separately carry the model's interpretation.
func (b Binding) LiteralField() string {
	if b.SourceField != "" {
		return b.SourceField
	}
	return b.Field
}

// SupportsUse checks declared links only. A label translation is still a
// model interpretation. It needs a source span and a separate request span.
func (f Fact) SupportsUse(question string) bool {
	if f.State == Derived {
		return true
	}
	if f.State != Confirmed {
		return false
	}
	if f.RequestEvidence != "" && (!strings.Contains(question, f.RequestEvidence) || !strings.Contains(f.RequestEvidence, f.Field)) {
		return false
	}
	return f.LiteralField() == f.Field || f.FieldEvidence != "" && f.RequestEvidence != ""
}

// Bind checks literal provenance. This does not certify a semantic inference.
func (s *Store) Bind(b Binding) (Fact, error) {
	if b.Kind == "number" {
		b.Value = SignedDecimal(b.Value)
	}
	ref, ok := s.Source(b.Source)
	label := b.LiteralField()
	if len(b.RequestEvidence) > 512 || strings.TrimSpace(label) != label || len(label) > 100 || len(b.FieldEvidence) > 2048 || (b.FieldEvidence != "" && (!strings.Contains(b.FieldEvidence, label) || !strings.Contains(ref.Excerpt, b.FieldEvidence))) {
		return Fact{}, ErrInvalid
	}
	split := b.SubjectEvidence != "" || b.ValueEvidence != ""
	if split {
		if b.Excerpt != "" || b.Subject == "" || b.SubjectEvidence == "" || b.ValueEvidence == "" ||
			len(b.SubjectEvidence)+len(b.ValueEvidence) > 2048 || !utf8.ValidString(b.SubjectEvidence) ||
			!strings.Contains(b.SubjectEvidence, b.Subject) || !strings.Contains(ref.Excerpt, b.SubjectEvidence) ||
			!strings.Contains(b.ValueEvidence, label) {
			return Fact{}, ErrInvalid
		}
		b.Excerpt = b.ValueEvidence
	}
	if !ok || b.Excerpt == "" || b.Subject != strings.TrimSpace(b.Subject) || b.Field != strings.TrimSpace(b.Field) || len(b.Field) > 100 || len(b.Subject) > 150 || len(b.Unit) > 32 || len(b.Excerpt) > 2048 || len(b.Value) > 512 || strings.TrimSpace(b.Field) == "" || strings.TrimSpace(b.Value) == "" || !utf8.ValidString(b.Excerpt) || !strings.Contains(ref.Excerpt, b.Excerpt) || b.Kind != "number" && !strings.Contains(b.Excerpt, b.Value) || !slices.Contains([]string{"text", "number", "date", "bool"}, b.Kind) {
		return Fact{}, ErrInvalid
	}
	if !split && b.Subject != "" && !strings.Contains(b.Excerpt, b.Subject) && !strings.Contains(ref.Heading, b.Subject) && !strings.Contains(ref.FileName, b.Subject) {
		return Fact{}, ErrInvalid
	}
	if b.Kind != "number" && b.Unit != "" {
		return Fact{}, ErrInvalid
	}
	literal := b
	literal.Field = label
	loc, state, err := locate(ref, literal)
	if state == Confirmed && b.FieldEvidence != "" {
		span := uniqueSpan(ref.Excerpt, b.FieldEvidence, 0)
		if span.End == 0 || loc.Field.End == 0 || loc.Field.Start < span.Start || loc.Field.End > span.End {
			state = Candidate
		}
	}
	if err != nil {
		return Fact{}, err
	}
	if split {
		b.Excerpt = ""
	}
	f := Fact{ID: "F" + strconv.Itoa(len(s.facts)+1), Binding: b, State: state, Location: loc}
	for _, v := range s.facts {
		if v.Binding == b && v.State != Withdrawn && v.State != Invalidated {
			return v, nil
		}
	}
	if len(s.facts) >= 80 {
		return Fact{}, ErrInvalid
	}
	for i, v := range s.facts {
		same := v.Slot == b.Slot && (b.Slot != "" || v.Subject == b.Subject)
		if state == Confirmed && same && v.Field == b.Field && v.TaskID == b.TaskID && (v.State == Confirmed || v.State == Conflict) && (v.Value != b.Value || v.Unit != b.Unit || v.Kind != b.Kind) {
			s.facts[i].State = Conflict
			f.State = Conflict
		}
	}
	s.facts = append(s.facts, f)
	s.Refresh()
	return f, nil
}
func (s *Store) Derive(task, field, value, unit string, parents []string) (Fact, error) {
	return s.derive("", "", task, field, value, unit, parents)
}

// DeriveAt identifies the execution, not the result. A shared execution
// may have separate task owners, each revocable without affecting the other.
func (s *Store) DeriveAt(question, step, task, field, value, unit string, parents []string) (Fact, error) {
	if step == "" {
		return Fact{}, ErrInvalid
	}
	return s.derive(question, step, task, field, value, unit, parents)
}
func (s *Store) derive(question, step, task, field, value, unit string, parents []string) (Fact, error) {
	if value == "" || field == "" {
		return Fact{}, ErrInvalid
	}
	for _, id := range parents {
		if f, ok := s.Get(id); !ok || !f.SupportsUse(question) {
			return Fact{}, ErrInvalid
		}
	}
	for _, v := range s.facts {
		if step == "" || v.OriginStepID != step {
			continue
		}
		if v.Field != field || v.Value != value || v.Unit != unit || !slices.Equal(v.Parents, parents) {
			return Fact{}, ErrInvalid
		}
		if v.TaskID == task {
			if v.State != Derived {
				return Fact{}, ErrInvalid
			}
			return v, nil
		}
	}
	if len(s.facts) >= 80 {
		return Fact{}, ErrInvalid
	}
	f := Fact{OriginStepID: step, ID: "F" + strconv.Itoa(len(s.facts)+1), Binding: Binding{TaskID: task, Field: field, Value: value, Unit: unit, Kind: "number"}, State: Derived, Parents: slices.Clone(parents)}
	s.facts = append(s.facts, f)
	return f, nil
}

// Parents always precede children. One forward pass invalidates the entire chain.
func (s *Store) Refresh() {
	live := map[string]bool{}
	for i := range s.facts {
		f := &s.facts[i]
		if f.State == Confirmed || f.State == Candidate {
			if _, ok := s.Source(f.Source); !ok {
				f.State = Invalidated
			}
		}
		if f.State == Derived {
			for _, id := range f.Parents {
				if !live[id] {
					f.State = Invalidated
					break
				}
			}
		}
		live[f.ID] = f.State == Confirmed || f.State == Derived
	}
}
func (s *Store) Revoke(task string) {
	for i := range s.facts {
		if s.facts[i].TaskID == task {
			s.facts[i].State = Withdrawn
		}
	}
	s.Refresh()
}
func (s *Store) Snapshot() []Fact {
	result := slices.Clone(s.facts)
	for i := range result {
		result[i].Parents = slices.Clone(result[i].Parents)
	}
	return result
}
func (s *Store) Get(id string) (Fact, bool) {
	for _, v := range s.facts {
		if v.ID == id {
			v.Parents = slices.Clone(v.Parents)
			return v, v.State == Confirmed || v.State == Derived
		}
	}
	return Fact{State: Missing}, false
}

// BindBatch applies a control call atomically. Replaying a binding is not progress.
func (s *Store) BindBatch(batch []Binding) ([]Fact, bool, error) {
	if len(batch) == 0 || len(batch) > 16 {
		return nil, false, ErrInvalid
	}
	temp := *s
	temp.facts = slices.Clone(s.facts)
	var ids []string
	for _, b := range batch {
		f, err := temp.Bind(b)
		if err != nil {
			return nil, false, err
		}
		ids = append(ids, f.ID)
	}
	// Ambiguous and conflicting bindings remain visible for correction,
	// but only newly usable evidence counts as progress.
	changed := false
	for _, f := range temp.facts[len(s.facts):] {
		changed = changed || f.State == Confirmed
	}
	s.facts = temp.facts
	var result []Fact
	for _, id := range ids {
		v, _ := s.Get(id)
		result = append(result, v)
	}
	return result, changed, nil
}

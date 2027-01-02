package tool

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/domain/chat"
	"context"
	"encoding/json"
)

type Category uint8

const (
	Local Category = iota
	Documents
	HistorySearch
	HistoryPage
	Media
	Live
)

type Presentation struct {
	Lines       []string
	Instruction string
	RejectClaim func(string) bool
}

// Contract is declared by the adapter, never supplied by model arguments.
type Contract struct {
	// Partial returns only displayable content, never tool arguments or handles.
	Partial func(Result) []string
	// SourceParameter names an adapter's document reference argument.
	SourceParameter string
	UseFactSource   bool // pass the verified fact ID instead of an ambiguous document ID
	TerminalTimeout bool
	ExternalAccess  bool // explicit external I/O for non-Live tools
	Present         func(context.Context, string, []chat.ToolStep, *citation.Registry) Presentation
	Guide           string
	// MatchSource verifies non-scalar argument structures against a fact ID.
	MatchSource     func(map[string]json.RawMessage, string, string) bool
	DerivedOutput   string
	DerivedLabel    string
	OperationLabel  func(operation string) string
	Category        Category
	Label           string
	Inputs, Outputs map[string]string
	Multiple        bool
	NoCache         bool
	// OperationKey returns an adapter-verified independent target for correction accounting.
	// args is a private decoded copy. Canonicalize only verified selectors.
	OperationKey func(question string, args map[string]any, scope []uint) string
	// Targets receives only verified dependency values. It cannot dispatch.
	Targets      func(string, []Target) []Target
	Direct       func(question string, step chat.ToolStep) string
	ValidateTask func(question string, t chat.Task, args map[string]json.RawMessage) error
}

func (r Registry) Find(c Category) (Entry, bool) {
	for _, d := range r.definitions {
		if e := r.byName[d.Name]; e.Contract.Category == c {
			return e, true
		}
	}
	return Entry{}, false
}
func (r Registry) Is(name string, c Category) bool {
	e, ok := r.Lookup(name)
	return ok && e.Contract.Category == c
}
func (r Registry) Historical(n string) bool { e, ok := r.Lookup(n); return ok && e.History }

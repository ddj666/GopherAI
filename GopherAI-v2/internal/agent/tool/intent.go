package tool

import "strings"

type IntentMode uint8

const (
	Allowed IntentMode = iota
	Required
	Forbidden
)

type Intent struct {
	Document, History IntentMode
	Tools             map[string]IntentMode
	DenyLive          bool
	ExternalBan       bool
}

func (i *Intent) setTool(name string, mode IntentMode) {
	// A later positive request cannot implicitly grant a denied tool.
	if i.Tools[name] == Forbidden {
		return
	}
	if i.Tools == nil {
		i.Tools = make(map[string]IntentMode)
	}
	i.Tools[name] = mode
}

func (i Intent) RequiredTool() bool {
	for _, mode := range i.Tools {
		if mode == Required {
			return true
		}
	}
	return false
}

func (i Intent) RequiresEvidence() bool {
	return i.Document == Required || i.History == Required || i.RequiredTool()
}

func (r Registry) Preferred(i Intent) string {
	if !r.Restricted() {
		return ""
	}
	name := ""
	for _, d := range r.definitions {
		if i.Tools[d.Name] == Required || i.History == Required && r.Is(d.Name, HistorySearch) {
			if name != "" {
				return ""
			}
			name = d.Name
		}
	}
	return name
}

// Routing carries only the text used to choose tools. Keep the original
// question intact for the model and for document retrieval.
type Routing struct {
	Text string
	Intent
	Context     ContextPolicy
	Files       DocumentPolicy
	Format      AnswerPolicy
	parsed      bool
	ToolContext bool
	router      *Router
}

func ParseIntent(q string) Intent { return ParseRouting(q).Intent }

const deniedMessage = "用户明确要求本轮不调用此工具。"

// Registry freezes one access decision per tool before planning, preparation
// and cache lookup. Live tools always perform external observation.
func (i Intent) Registry(entries ...Entry) (Registry, error) {
	scoped := make([]Entry, len(entries))
	for j, e := range entries {
		scoped[j] = i.Restrict(e)
	}
	return NewRegistry(scoped...)
}

func (i Intent) Restrict(e Entry) Entry {
	var mode IntentMode
	switch e.Contract.Category {
	case Documents:
		mode = i.Document
	case HistoryPage, HistorySearch, Media:
		mode = i.History
	}
	var named IntentMode
	if e.Definition != nil {
		named = i.Tools[e.Definition.Name]
	}
	if mode == Forbidden || named == Forbidden || (e.Contract.Category == Live || e.Contract.ExternalAccess) && (i.ExternalBan || i.DenyLive && named != Required) {
		e.Unavailable = deniedMessage
	}
	return e
}
func (r Registry) Restricted() bool {
	for _, e := range r.byName {
		if e.Unavailable == deniedMessage {
			return true
		}
	}
	return false
}

// A policy remains in force when the registry omits an unavailable tool.
func (r Routing) Unbacked(basis, answer string) bool {
	if !r.ToolContext || r.router == nil {
		return false
	}
	for _, p := range r.router.policies {
		if p.UnbackedReading != nil && p.NeedsContext != nil && p.NeedsContext(r.Text) && p.UnbackedReading(basis, answer) {
			return true
		}
	}
	return false
}

// KnowledgeNeedsTopic separates a weak adapter hint from a request involving
// the capability itself. Hints alone do not turn a unit into an observation.
func (r Routing) KnowledgeNeedsTopic(answer string) bool {
	if r.router == nil || !r.ToolContext {
		return false
	}
	for _, p := range r.router.policies {
		if p.NeedsContext == nil || !p.NeedsContext(r.Text) {
			continue
		}
		without := r.Text
		for _, h := range p.Hints {
			if h != "" {
				without = strings.ReplaceAll(without, h, " ")
			}
		}
		if p.NeedsContext(without) || p.NeedsContext(answer) && p.UnbackedReading != nil && p.UnbackedReading("", answer) {
			return true
		}
	}
	return false
}

package tool

import (
	"GopherAI/internal/domain/chat"
	"context"
	"fmt"

	"github.com/cloudwego/eino/schema"
)

type Result struct {
	CallID      string          `json:"-"`
	TaskIDs     []string        `json:"-"`
	ToolName    string          `json:"-"`
	ErrorCode   string          `json:"errorCode,omitempty"`
	Retryable   bool            `json:"retryable,omitempty"`
	Attempts    int             `json:"-"`
	DurationMS  int64           `json:"-"`
	Degraded    bool            `json:"degraded,omitempty"`
	DocumentIDs []uint          `json:"-"`
	Merge       *Deferred       `json:"-"`
	History     []HistoryMatch  `json:"matches,omitempty"`
	SourceRef   string          `json:"sourceRef,omitempty"`
	Status      string          `json:"status"`
	Message     string          `json:"message,omitempty"`
	Data        []string        `json:"data,omitempty"`
	Documents   []chat.Citation `json:"documents,omitempty"`
	Files       []DocumentName  `json:"files,omitempty"`
}

type HistoryMatch struct {
	TurnID  uint   `json:"turnId"`
	Excerpt string `json:"excerpt"`
	Role    string `json:"role"`
}

type DocumentName struct {
	ID       uint   `json:"id,string"`
	FileName string `json:"fileName"`
}

type ArgumentsKey struct {
	Text string
	ID   uint
}

type Call struct {
	Key        ArgumentsKey
	Input      string
	Progress   string
	LogDetails string
	Execute    func(context.Context, int) Result
	// Bind 为已校验的调用补上当前来源，缓存只存原始结果。
	Bind func(Result) Result
}

type Entry struct {
	Definition  *schema.ToolInfo
	Unavailable string
	Exhausted   func() bool
	Satisfied   func(Call, Result) bool
	History     bool
	Verbatim    bool
	Prepare     func(string) (Call, Result)
	Step        func(Call, Result) (input, output string)
}

type Registry struct {
	definitions []*schema.ToolInfo
	byName      map[string]Entry
}

func NewRegistry(entries ...Entry) (Registry, error) {
	registry := Registry{byName: make(map[string]Entry, len(entries))}
	for _, entry := range entries {
		if entry.Definition == nil || entry.Definition.Name == "" || entry.Prepare == nil {
			return Registry{}, fmt.Errorf("invalid tool registration")
		}
		name := entry.Definition.Name
		if _, exists := registry.byName[name]; exists {
			return Registry{}, fmt.Errorf("duplicate tool %q", name)
		}
		registry.byName[name] = entry
		if entry.Unavailable == "" {
			registry.definitions = append(registry.definitions, entry.Definition)
		}
	}
	return registry, nil
}

func (r Registry) Definitions() []*schema.ToolInfo { return r.definitions }

func (r Registry) Lookup(name string) (Entry, bool) {
	entry, found := r.byName[name]
	return entry, found
}

func (e Entry) ResultStep(name string, call Call, result Result) chat.ToolStep {
	step := chat.ToolStep{Name: name, Input: call.Input, Status: "ok", SourceRef: result.SourceRef}
	if e.Step != nil {
		step.Input, step.Output = e.Step(call, result)
	}
	if result.Status != "ok" && result.Status != "no_match" {
		step.Status, step.Output = "failed", result.Message
		step.ErrorCode = result.Status
	} else if step.Output == "" {
		step.Output = result.Message
	}
	return step
}

type Deferred struct{ Apply func(*Result) }

func (r Result) Cacheable() bool {
	return !r.Degraded && (r.Status == "ok" || r.Status == "no_match" || r.Status == "no_document" || r.Status == "empty_scope")
}
func (r *Result) Classify() {
	if r.ErrorCode != "" || r.Status == "ok" {
		return
	}
	switch r.Status {
	case "invalid":
		r.ErrorCode = "invalid_arguments"
	case "out_of_scope":
		r.ErrorCode = "permission_denied"
	case "limit", "exhausted":
		r.ErrorCode = "budget_exhausted"
	case "no_match", "no_document", "not_found", "empty_scope":
		r.ErrorCode = "insufficient_evidence"
	default:
		r.ErrorCode = r.Status
	}
}

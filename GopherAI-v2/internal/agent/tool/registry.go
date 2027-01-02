package tool

import (
	"GopherAI/internal/domain/chat"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/schema"
)

// Correction is model feedback only. Retryable is reserved for transport failures.
type Correction struct {
	Correctable bool   `json:"correctable,omitempty"`
	Action      string `json:"action,omitempty"`
	Field       string `json:"field,omitempty"`
	TaskID      string `json:"taskId,omitempty"`
}
type Result struct {
	Correction
	OriginStepID string            `json:"-"` // first actual execution, preserved on cache hits
	Expression   string            `json:"-"` // verified adapter display, never supplied by a model
	DerivedID    string            `json:"-"`
	BindingIDs   []string          `json:"-"`
	Parents      []string          `json:"-"`
	Outputs      map[string]string `json:"outputs,omitempty"`
	*TextRange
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
	Offset int
	Text   string
	ID     uint
}

type Call struct {
	DocumentIDs    []uint   // requested search scope, distinct from the IDs hit
	RequiredFields []string // optional coverage declaration for this scope
	Targets        []Target // validated model declarations, never executable requests
	Key            ArgumentsKey
	Input          string
	Progress       string

	Execute func(context.Context, int) Result
	// Bind 为已校验的调用补上当前来源，缓存只存原始结果。
	Bind func(Result) Result
}

type Entry struct {
	Contract    Contract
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
		if entry.Definition == nil || entry.Definition.Name == "" || entry.Definition.Name == "submit_plan" || entry.Definition.Name == "bind_evidence" || entry.Prepare == nil {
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

// Outcome is the public projection of one attempt or a final result.
// Empty results are successful reads, never evidence of a matching fact.
func Outcome(status string) (state, outcome string) {
	switch status {
	case "ok":
		return "ok", ""
	case "no_match":
		return "ok", "empty"
	case "no_document", "empty_scope", "unavailable":
		return "failed", "unavailable"
	case "cancelled", "canceled":
		return "canceled", ""
	case "timeout", "stopped":
		return status, ""
	default:
		return "failed", ""
	}
}

func (e Entry) ResultStep(name string, call Call, result Result) chat.ToolStep {
	step := chat.ToolStep{Name: name, Input: call.Input, Status: "ok", SourceRef: result.SourceRef}
	if e.Step != nil {
		step.Input, step.Output = e.Step(call, result)
	}
	state, outcome := Outcome(result.Status)
	step.Outcome = outcome
	if state != "ok" {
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
		r.Feedback(InvalidArgument)
	case "blocked":
		r.Feedback(DependencyNotReady)
	case "unavailable":
		if r.Message == deniedMessage {
			r.ErrorCode = "USER_FORBIDDEN"
		} else {
			r.ErrorCode = "unavailable"
		}
	case "cancelled":
		r.ErrorCode = "CANCELLED"
	case "out_of_scope":
		r.ErrorCode = PermissionDenied
	case "limit", "exhausted":
		r.ErrorCode = "BUDGET_EXHAUSTED"
	case "no_match", "no_document", "not_found", "empty_scope":
		r.ErrorCode = "insufficient_evidence"
	default:
		r.ErrorCode = r.Status
	}
}

// DecodeStrictJSON accepts one JSON value with no unknown struct fields.
// Each tool owns its size limit, shape checks and error feedback.
func DecodeStrictJSON(raw string, target any) bool {
	if !json.Valid([]byte(raw)) {
		return false
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(target) == nil
}

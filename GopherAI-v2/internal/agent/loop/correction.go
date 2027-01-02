package loop

import (
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/executor"
	"GopherAI/internal/agent/task"
	"GopherAI/internal/agent/tool"
	"encoding/json"
	"github.com/cloudwego/eino/schema"
	"slices"
	"strings"
)

// One ledger per Run. Model call IDs and plan versions are not operation
// identities. A retry by the transport never touches this ledger.
type correctionLedger struct {
	decisions int
	failures  map[operation]failure
	seen      map[failedInput]bool
}
type operation struct{ tool, owner, target string }
type failedInput struct {
	op             operation
	args, revision string
}
type failure struct {
	code, revision string
	exhausted      bool
}

func operationInput(p *planning, name, raw string) failedInput {
	op := operation{tool: name}
	if len(raw) > 65536 {
		return failedInput{op: op, args: raw}
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var args map[string]any
	if dec.Decode(&args) != nil || args == nil || !json.Valid([]byte(raw)) {
		return failedInput{op: op, args: strings.TrimSpace(raw)}
	}
	var ids []string
	if tasks, ok := args["taskIds"].([]any); ok {
		for _, v := range tasks {
			if id, ok := v.(string); ok {
				ids = append(ids, id)
			}
		}
	}
	entry, _ := p.registry.Lookup(name)
	if fn := entry.Contract.OperationKey; fn != nil {
		op.target = fn(p.question, args, p.documents)
	}
	if name == bindName {
		var params struct{ Facts []evidence.Binding }
		if json.Unmarshal([]byte(raw), &params) == nil && len(params.Facts) > 0 {
			b := params.Facts[0]
			ids = []string{b.TaskID}
			op.target = b.Subject + "\x00" + b.Field
			if ref, ok := p.store.Source(b.Source); ok {
				op.target += "\x00" + ref.ID
			}
		}
	}
	var rev []string
	if p.current != nil {
		if len(ids) == 0 {
			for _, t := range p.current.Tasks {
				if t.Tool == name && t.Status == "ready" {
					ids = append(ids, t.ID)
				}
			}
		}
		slices.Sort(ids)
		for _, id := range ids {
			t := task.Find(p.current, id)
			if t == nil || t.Tool != name && name != bindName {
				continue
			}
			op.owner += id + "\x00"
			for _, dep := range t.DependsOn {
				if d := task.Find(p.current, dep); d != nil && d.Status == "completed" {
					rev = append(rev, d.ID+"="+strings.Join(d.SourceIDs, ","))
				}
			}
		}
	}
	// Only referenced, live sources or dependencies change retry eligibility.
	var visit func(any)
	visit = func(x any) {
		switch v := x.(type) {
		case map[string]any:
			for k, y := range v {
				if k == "sourceId" || k == "sourceRef" || k == entry.Contract.SourceParameter && k != "" {
					if id, ok := y.(string); ok && id != "" {
						if _, ok := p.store.Source(id); ok {
							rev = append(rev, id)
						}
						if _, ok := p.store.Get(id); ok {
							rev = append(rev, id)
						}
					}
				}
				visit(y)
			}
		case []any:
			for _, y := range v {
				visit(y)
			}
		}
	}
	visit(args)
	slices.Sort(rev)
	data, _ := json.Marshal(args)
	return failedInput{op, string(data), strings.Join(slices.Compact(rev), "\x00")}
}

const maxCorrectionDecisions = 2

func (l *correctionLedger) blocked(key failedInput) bool {
	if l.seen[key] {
		return true
	}
	old, ok := l.failures[key.op]
	return ok && old.exhausted && old.revision == key.revision
}

// A batch of independent mistakes permits a single next decision. An
// alternative strategy need not repeat the rejected operation.
func (l *correctionLedger) observe(key failedInput, r tool.Result) bool {
	if !r.Correctable {
		if r.Status == "ok" {
			delete(l.failures, key.op)
		}
		return false
	}
	if l.seen == nil {
		l.seen = make(map[failedInput]bool)
		l.failures = make(map[operation]failure)
	}
	prev := l.failures[key.op]
	repeated := prev.code == r.ErrorCode && prev.revision == key.revision
	l.seen[key] = true
	exhausted := repeated || l.decisions >= maxCorrectionDecisions
	l.failures[key.op] = failure{r.ErrorCode, key.revision, exhausted}
	return !exhausted
}

// Apply correction limits to the current batch and its model-visible messages together.
func (l *correctionLedger) feedback(keys []failedInput, requests []executor.Request, records []toolRecord, messages []*schema.Message) (correctable, limited bool) {
	for i, key := range keys {
		r := &records[i]
		if l.observe(key, r.result) {
			correctable = true
		} else if r.result.Correctable || requests[i].Control != nil && r.result.Status == "limit" {
			limited = true
			r.result.Correctable = false
			r.result.Action = ""
			r.setPayload(messages, toolPayload(r.result))
		}
	}
	return correctable, limited
}

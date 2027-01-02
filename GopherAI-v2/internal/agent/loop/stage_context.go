package loop

import (
	"encoding/json"
	"github.com/cloudwego/eino/schema"
	"strings"
)

// Only the model copy can contain serverState. Keep each accepted batch immutable
// and retain the normal system instruction when the last batch cannot carry it.
func stageContext(messages []*schema.Message, records []toolRecord, base, hint string, enabled bool) {
	// Reset the transient system fallback before deciding where this round belongs.
	messages[0] = schema.SystemMessage(base)
	if enabled && len(records) > 0 && hint != "" {
		last := len(records) - 1
		for i := last; i >= 0 && records[i].round == records[last].round; i-- {
			r := &records[i]
			if r.verbatim {
				continue
			}
			if _, ok := withState(r.payload, hint); !ok {
				continue
			}
			r.state = hint
			return
		}
	}
	// Avoid an earlier snapshot contradicting the authoritative fallback.
	for i := range records {
		records[i].state = ""
	}
	messages[0] = schema.SystemMessage(base + hint)
}

func withState(payload, hint string) (string, bool) {
	if !strings.HasSuffix(payload, "}") || len(payload) < 3 {
		return payload, false
	}
	value, _ := json.Marshal(hint)
	result := payload[:len(payload)-1] + ",\"serverState\":" + string(value) + "}"
	if !withinToolBudget(result) {
		return payload, false
	}
	return result, true
}

func addStageContext(out []*schema.Message, records []toolRecord) {
	// Attach the authoritative state first. If the final model copy cannot hold it,
	// restore the system fallback without undoing any compaction or adding stale state.
	attached := false
	for i := len(records) - 1; i >= 0; i-- {
		r := records[i]
		if r.state == "" || r.verbatim {
			continue
		}
		if payload, ok := withState(out[r.index].Content, r.state); ok {
			out[r.index] = schema.ToolMessage(payload, r.callID)
			attached = true
		} else if !attached {
			out[0] = schema.SystemMessage(out[0].Content + r.state)
			return
		}
	}
}

func dropEarlierStates(records []toolRecord) bool {
	latest, changed := false, false
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].state == "" {
			continue
		}
		if latest {
			records[i].state = ""
			changed = true
		}
		latest = true
	}
	return changed
}

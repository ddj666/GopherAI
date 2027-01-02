package tool

import (
	"GopherAI/internal/agent/history"
	"GopherAI/internal/domain/document"
	"encoding/json"
	"strings"
)

func ParseExpand(raw string) (history.TurnRef, Result) {
	invalid := Result{Status: "invalid", Message: "请只传 turnId（如 T3）或 ordinal（如 3），使用正整数。"}
	var args map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &args) != nil {
		return history.TurnRef{}, invalid
	}
	turn, hasID := args["turnId"]
	ordinal, hasOrdinal := args["ordinal"]
	if hasID == hasOrdinal {
		return history.TurnRef{}, invalid
	}
	kind := history.Legacy
	var value string
	if hasOrdinal {
		kind = history.Ordinal
		value = string(ordinal)
	} else {
		if json.Unmarshal(turn, &value) != nil {
			return history.TurnRef{}, invalid
		}
		value = strings.TrimSpace(value)
		switch {
		case strings.HasPrefix(value, "T") || strings.HasPrefix(value, "t"):
			kind = history.Exact
			value = value[1:]
		case strings.HasSuffix(value, "轮"):
			kind = history.Ordinal
			value = strings.TrimSuffix(strings.TrimPrefix(value, "第"), "轮")
		}
	}
	id, ok := document.ParseID(strings.TrimSpace(value))
	if !ok {
		return history.TurnRef{}, invalid
	}
	var offset int
	if n, ok := args["offset"]; ok && (string(n) == "null" || json.Unmarshal(n, &offset) != nil || offset < 0) {
		return history.TurnRef{}, Result{Status: "invalid", Message: "offset 必须为非负整数。"}
	}
	return history.TurnRef{Kind: kind, Value: id, Offset: offset}, Result{}
}

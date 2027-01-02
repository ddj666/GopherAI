package document

import (
	"GopherAI/internal/domain/document"
	"encoding/json"
	"slices"
	"strconv"
)

// The query may be malformed. Attribute the failure only to a separately
// validated, authorized target. Never use this partial parse to execute.
func operationKey(_ string, args map[string]any, scope []uint) string {
	raw, exists := args["documentIds"]
	items, ok := raw.([]any)
	if len(scope) == 0 || exists && !ok || len(items) > document.MaxDocuments {
		return ""
	}
	var ids []uint
	for _, v := range items {
		s, isString := v.(string)
		if n, ok := v.(json.Number); ok {
			s = n.String()
		} else if !isString {
			return ""
		}
		id, valid := document.ParseID(s)
		if !valid || !slices.Contains(scope, id) {
			return ""
		}
		ids = append(ids, id)
	}
	// A target can be inferred for the operation budget. It is not a
	// supplied argument, especially for section reads which require one ID.
	explicit := len(ids) > 0
	if !explicit {
		ids = slices.Clone(scope)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if explicit {
		args["documentIds"] = ids
	}
	key, _ := json.Marshal(ids)
	// A section is an independent target only in a single authorized file.
	if len(ids) == 1 {
		if n, ok := args["sectionId"].(json.Number); ok {
			if id, e := strconv.ParseUint(n.String(), 10, 32); e == nil && id != 0 {
				return string(key) + "/" + n.String()
			}
		}
	}
	return string(key)
}

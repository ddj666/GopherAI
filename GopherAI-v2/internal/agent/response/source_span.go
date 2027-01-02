package response

import (
	"GopherAI/internal/agent/citation"
	"strings"
)

// Match whole statements on the frozen registry. No partial number, label,
// presentation flag or neighbouring quotation can authorize another span.
func sourceSpans(line string, refs *citation.Registry) CheckedClaims {
	if refs.HasExactExcerpt(line) {
		return CheckedClaims{Text: line}
	}
	var out strings.Builder
	markers := refs.DocumentMarkers()
	rejected := false
	for len(line) > 0 {
		n := len(line)
		for i, r := range line {
			if strings.ContainsRune("。！？；;!?\n", r) {
				n = i + len(string(r))
				break
			}
		}
		s := line[:n]
		line = line[n:]
		ok := false
		for _, id := range markers {
			if src := refs.Resolve(strings.Trim(id, "[]")); src != nil && CompleteStatement(src.Excerpt, s) {
				ok = true
				break
			}
		}
		if ok {
			out.WriteString(s)
		} else if strings.TrimSpace(s) != "" {
			rejected = true
		}
	}
	return CheckedClaims{Text: out.String(), Rejected: rejected}
}

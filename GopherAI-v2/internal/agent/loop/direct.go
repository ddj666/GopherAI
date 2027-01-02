package loop

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/response"
	"GopherAI/internal/agent/tool"
	"encoding/json"
	"github.com/cloudwego/eino/schema"
	"strings"
)

// Only used when a live-tool hint leaves the basis of a no-call answer ambiguous.
// The envelope is private to this decision and must not enter history.
func decodeDirect(msg *schema.Message, route tool.Routing) (example, ok bool) {
	var d struct {
		Mode   string
		Basis  string
		Answer string
		Topic  string
	}
	if json.Unmarshal([]byte(msg.Content), &d) != nil || d.Mode != "direct" || strings.TrimSpace(d.Answer) == "" || citation.ContainsMarker(d.Answer) || citation.DiscardIncomplete(d.Answer) != d.Answer {
		return false, false
	}
	switch d.Basis {
	case "example":
		msg.Content = "假设示例（非实时观测）\n\n" + d.Answer
		return true, true
	case "general_knowledge":
		// A no-call answer in an ambiguous tool context must explicitly
		// identify the concept being explained, using the user's own text.
		if response.BareValue(d.Answer) && route.Unbacked("", d.Answer) {
			return false, false
		}
		if route.KnowledgeNeedsTopic(d.Answer) {
			topic := strings.TrimSpace(d.Topic)
			if topic == "" || len(topic) > 256 || !strings.Contains(route.Text, topic) {
				return false, false
			}
		}
		msg.Content = d.Answer
		return false, true
	}
	return false, false
}

// Plain prose is a candidate for semantic review, never a fallback parser
// for incomplete control JSON or unsourced references.
func reviewableProse(s string, route tool.Routing) bool {
	s = strings.TrimSpace(s)
	return s != "" && len(s) <= 8192 && !strings.ContainsAny(s, "{}[]`") && !citation.ContainsMarker(s) && citation.DiscardIncomplete(s) == s && !route.Unbacked("", s)
}

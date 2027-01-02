package runtime

import (
	"errors"
	"github.com/cloudwego/eino/schema"
)

// A terminal delta may carry the last text. After it, permit metadata and
// repeated empty stop markers only. Never splice tool and text responses.
type finalState struct{ text, tool, stop, toolsDone bool }

func (s *finalState) accept(m *schema.Message) error {
	reason := ""
	if m.ResponseMeta != nil {
		reason = m.ResponseMeta.FinishReason
	}
	tool, text := len(m.ToolCalls) > 0, m.Content != ""
	if (s.stop || s.toolsDone) && (text || tool) || tool && (text || s.text) || text && s.tool {
		return errors.New("conflicting final response frames")
	}
	s.tool = s.tool || tool
	s.text = s.text || text
	switch reason {
	case "":
	case "stop":
		if s.toolsDone {
			return errors.New("conflicting terminal markers")
		}
		s.stop = true
	case "tool_calls":
		s.toolsDone = true
		if !s.tool || s.stop {
			return errors.New("unexpected tool completion")
		}
	default:
		return errors.New("incomplete final reply")
	}
	return nil
}

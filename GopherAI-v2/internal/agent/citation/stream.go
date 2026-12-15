package citation

import "strings"

// Separate the tail of a potential citation from text that can be sent immediately.
func splitCitationTail(text string) (ready, tail string) {
	i := strings.LastIndexAny(text, "[【［〔")
	if i < 0 {
		return text, ""
	}
	rest := text[i+len("["):]
	if text[i] != '[' {
		rest = text[i+len("【"):]
	}
	rest = strings.TrimLeft(rest, " \t")
	if rest == "" || rest == "D" {
		return text[:i], text[i:]
	}
	if rest[0] == 'D' && len(rest) > 1 && rest[1] >= '0' && rest[1] <= '9' {
		digits := strings.TrimRight(rest[1:], " \t")
		if !strings.ContainsFunc(digits, func(r rune) bool { return r < '0' || r > '9' }) {
			return text[:i], text[i:]
		}
	}
	return text, ""
}

func isOpeningBracket(tail string) bool {
	tail = strings.TrimRight(tail, " \t")
	return tail == "[" || tail == "【" || tail == "［" || tail == "〔"
}

func DiscardIncomplete(text string) string {
	ready, tail := splitCitationTail(text)
	if isOpeningBracket(tail) {
		return text
	}
	return ready
}

type Stream struct {
	registry *Registry
	deliver  func(string) error
	tail     string
}

func (d *Registry) Stream(deliver func(string) error) *Stream {
	return &Stream{registry: d, deliver: deliver}
}

func (s *Stream) Push(content string) error {
	var ready string
	text := s.tail + content
	ready, s.tail = splitCitationTail(text)
	// 文件名和编号可能横跨多个片段，仅缓存仍可能匹配的末尾。
	if s.tail == "" {
		if i := strings.LastIndexByte(text, '['); i >= 0 && !strings.Contains(text[i:], "]") {
			for marker := range s.registry.named {
				if strings.HasPrefix(marker, text[i:]) {
					ready, s.tail = text[:i], text[i:]
					break
				}
			}
		}
	}
	ready, _ = s.registry.Clean(ready)
	if ready == "" {
		return nil
	}
	return s.deliver(ready)
}

func (s *Stream) Flush() error {
	if tail := DiscardIncomplete(s.tail); tail != "" {
		return s.deliver(tail)
	}
	return nil
}

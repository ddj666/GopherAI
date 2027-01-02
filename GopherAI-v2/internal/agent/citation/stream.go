package citation

import (
	"regexp"
	"strings"
)

// Hold a split source label until it can be distinguished from normal prose.
var labelTail = regexp.MustCompile(`^(?:来|来源[ \t]*(?:[:：][ \t]*)?)$`)
var idTail = regexp.MustCompile(`^` + sourcePrefix + `D(?:[0-9]+[ \t]*)?$`)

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
	if rest == "" || labelTail.MatchString(rest) || idTail.MatchString(rest) {
		return text[:i], text[i:]
	}
	return text, ""
}

func isOpeningBracket(tail string) bool {
	tail = strings.TrimRight(tail, " \t")
	return tail == "[" || tail == "【" || tail == "［" || tail == "〔"
}

type Stream struct {
	registry *Registry
	deliver  func(string) error
	parser   Scanner
	midLine  bool
	possible strings.Builder
}

func (d *Registry) Stream(deliver func(string) error) *Stream {
	return &Stream{registry: d, deliver: deliver, parser: Scanner{registry: d}}
}

// RemovedLabel distinguishes a cleaned candidate from intentional markup.
func (s *Stream) RemovedLabel() bool { return s.parser.removed }

func (s *Stream) Push(text string) error { return s.write(text, false) }
func (s *Stream) Flush() error           { return s.write("", true) }
func (s *Stream) write(text string, final bool) error {
	if len(s.registry.excerpts) == 0 {
		return s.normal(text, final)
	}
	if s.possible.Len() != 0 {
		s.possible.WriteString(text)
		text = s.possible.String()
		// Keep the intact buffer across tiny fragments of one excerpt.
		if _, _, more := s.registry.excerpt(text, final); more {
			return nil
		}
		s.possible.Reset()
	}
	for len(text) > 0 {
		if !s.midLine && s.parser.width == 0 && s.parser.link.depth == 0 {
			n, _, more := s.registry.excerpt(text, final)
			if more {
				s.possible.WriteString(text)
				return nil
			}
			if n > 0 {
				if err := s.normal("", true); err != nil {
					return err
				}
				if err := s.deliver(text[:n]); err != nil {
					return err
				}
				text = text[n:]
				continue
			}
		}
		n := strings.IndexByte(text, '\n') + 1
		s.midLine = n == 0
		if n == 0 {
			n = len(text)
		}
		if err := s.normal(text[:n], false); err != nil {
			return err
		}
		text = text[n:]
	}
	if final {
		return s.normal("", true)
	}
	return nil
}

func (s *Stream) normal(text string, final bool) error {
	out := s.parser.feed(text, final, s.registry.normalize)
	if out != "" {
		return s.deliver(out)
	}
	return nil
}

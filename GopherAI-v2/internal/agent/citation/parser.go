package citation

import (
	"strings"
	"unicode/utf8"
)

// Hold at most one possible label or delimiter. The raw suffix gives a round
// marker the same lexical context even if the model splits the preceding word.
const maxLabel = 1024

// SpanKind distinguishes raw Markdown from possible source labels.
type SpanKind uint8

const (
	Prose SpanKind = iota
	Literal
	Link
	Label
	RoundLabel
)

// Scanner retains Markdown state for one answer. Its zero value is ready to use.
type Scanner struct {
	registry       *Registry
	tail, previous string
	delimiter      byte
	width          int
	link           linkState
	escape, fenced bool
	removed        bool
}
type visitor func(marker string, round bool) string

// Fences may be indented by up to three spaces. A delimiter in a string
// literal inside a fenced block must not close it, even across chunks.
func (p *Scanner) lineStart(prefix string) bool {
	if len(prefix) < 4 {
		prefix = p.previous + prefix
	}
	prefix = prefix[max(0, len(prefix)-4):]
	line := prefix[strings.LastIndexByte(prefix, '\n')+1:]
	return len(line) <= 3 && strings.Trim(line, " ") == ""
}

func (p *Scanner) feed(text string, final bool, visit visitor) string {
	var out strings.Builder
	// Scan every byte, but reuse the immutable input for a single,
	// unchanged span. A partial span may be followed by a split marker.
	total := len(p.tail) + len(text)
	var whole string
	// The builder callback never returns an error.
	_ = p.Scan(text, final, func(s string, k SpanKind) error {
		if k == Label || k == RoundLabel {
			s = visit(s, k == RoundLabel)
			if s == "" {
				p.removed = true
			}
		} else if len(s) == total {
			whole = s
			return nil
		}
		out.WriteString(s)
		return nil
	})
	if whole != "" {
		return whole
	}
	return out.String()
}

// Keep a bounded suffix for up to two nested triple emphasis runs.
const maxEmphasis = 6

// LabelEnvelope returns the original bytes owned by a scanner-recognized
// label. Opening and closing marks must mirror one another exactly.
func LabelEnvelope(s string, start, end int) (int, int) {
	left := emphasisStart(s, start)
	width := start - left
	if width == 0 || len(s)-end < width {
		return start, end
	}
	for i := 0; i < width; i++ {
		if s[start-1-i] != s[end+i] {
			return start, end
		}
	}
	right := end + width
	if right < len(s) && s[right] == s[left] {
		return start, end
	}
	return left, right
}

func emphasisStart(s string, end int) int {
	i := end
	for i > 0 && end-i < maxEmphasis && (s[i-1] == '*' || s[i-1] == '_') {
		i--
	}
	if i > 0 && s[i-1] == '\\' {
		return end
	}
	return i
}

// Scan emits unmodified spans, apart from the existing incomplete citation
// cleanup at EOF. A sink error aborts the answer. Call with final only at EOF.
func (p *Scanner) Scan(text string, final bool, write func(string, SpanKind) error) error {
	text = p.tail + text
	p.tail = ""
	start := 0
	emit := func(end int, kind SpanKind) error {
		if end == start {
			return nil
		}
		s := text[start:end]
		start = end
		return write(s, kind)
	}
	i := 0
	for i < len(text) {
		b := text[i]
		if p.link.depth > 0 {
			if p.link.consume(b) {
				i++
			}
			if p.link.depth == 0 {
				if err := emit(i, Link); err != nil {
					return err
				}
			}
			continue
		}
		if p.escape {
			p.escape = false
			i++
			continue
		}
		if b == '\\' && p.width == 0 {
			p.escape = true
			i++
			continue
		}
		if b == '`' || b == '~' {
			j := i + 1
			for j < len(text) && text[j] == b && j-i < maxLabel {
				j++
			}
			if j == len(text) && !final && j-i < maxLabel {
				break
			}
			n := j - i
			if p.width == 0 && (b == '`' || n >= 3) {
				if err := emit(i, Prose); err != nil {
					return err
				}
				p.width, p.delimiter = n, b
				p.fenced = n >= 3 && p.lineStart(text[:i])
			} else if p.delimiter == b && ((!p.fenced && n == p.width) ||
				(p.fenced && n >= p.width && p.lineStart(text[:i]))) {
				if err := emit(j, Literal); err != nil {
					return err
				}
				p.width, p.fenced = 0, false
			}
			i = j
			continue
		}
		if p.width > 0 || b != '[' && b < 128 {
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(text[i:])
		if !strings.ContainsRune("[【［〔（", r) {
			i += n
			continue
		}
		round := r == '（'
		closes := "]】］〕"
		if round {
			// An ordinary opening parenthesis need not stall the stream.
			if i+n < len(text) && text[i+n] != 'D' {
				i += n
				continue
			}
			closes = "）"
		}
		limit := min(len(text), i+maxLabel)
		part := text[i+n : limit]
		end := strings.IndexAny(part, closes+"\n")
		if end < 0 {
			if !final && limit == len(text) && len(text)-i < maxLabel {
				break
			}
			if final && !round && limit == len(text) {
				ready, tail := splitCitationTail(text[i:])
				if ready == "" && tail != "" && !isOpeningBracket(tail) && !labelTail.MatchString(strings.TrimLeft(tail, "[【［〔 \t")) {
					return emit(i, Prose)
				}
			}
			i += n
			continue
		}
		end += i + n
		if text[end] == '\n' {
			i += n
			continue
		}
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
		if r == '[' && text[end-1] == ']' {
			if end == len(text) && !final {
				break
			}
			if end < len(text) && text[end] == '(' {
				if err := emit(i, Prose); err != nil {
					return err
				}
				p.link = linkState{depth: 1}
				i = end + 1
				continue
			}
		}
		label := text[i:end]
		if round {
			prefix := text[max(0, i-contextBytes):i]
			if i < contextBytes {
				prefix = p.previous + prefix
			}
			if p.protectRound(prefix, label) {
				i = end
				continue
			}
		}
		if !round && (strings.ContainsAny(text[i+n:end-size], "[【［〔（") || strings.ContainsAny(label, "`~")) {
			i += n
			continue
		}
		if round && strings.ContainsAny(text[i+n:end-size], "（[【［〔`~") {
			i += n
			continue
		}
		// Raw Scan and verification views keep every byte. When the
		// delivery view drops a label, also drop its own paired marks.
		right := end
		if p.registry != nil && !p.registry.retainUnknown && !round && i > start && (text[i-1] == '*' || text[i-1] == '_') && p.registry.normalize(label, false) == "" {
			left := emphasisStart(text, i)
			if left < i && !(left == 0 && (strings.HasSuffix(p.previous, "\\") || strings.HasSuffix(p.previous, text[:1]))) {
				if !final && len(text)-end <= i-left && strings.Trim(text[end:], "*_") == "" {
					break
				}
				left, right = LabelEnvelope(text, i, end)
				if err := emit(left, Prose); err != nil {
					return err
				}
				start = i
			}
		}
		if err := emit(i, Prose); err != nil {
			return err
		}
		kind := Label
		if round {
			kind = RoundLabel
		}
		if err := emit(end, kind); err != nil {
			return err
		}
		start, i = right, right
	}
	// Wait for the next span before exposing a potential opening
	// delimiter. Code and links retain their existing streaming behavior.
	if !final && p.registry != nil && !p.registry.retainUnknown && p.width == 0 && p.link.depth == 0 && i > start && (text[i-1] == '*' || text[i-1] == '_') {
		i = start + emphasisStart(text[start:i], i-start)
	}
	kind := Prose
	if p.width > 0 {
		kind = Literal
	} else if p.link.depth > 0 {
		kind = Link
	}
	p.tail = strings.Clone(text[i:])
	if final {
		p.link = linkState{}
	}
	if i > 0 {
		prev := p.previous + text[max(0, i-contextBytes):i]
		p.previous = strings.Clone(contextSuffix(prev))
	}
	// i is the boundary between committed text and a possible split marker.
	return emit(i, kind)
}

// IsDocumentLabel only accepts a complete scanner token. Unknown square IDs
// are invalid citations, while unknown round IDs may be literal product codes.
func (d *Registry) IsDocumentLabel(s string, kind SpanKind) bool {
	switch kind {
	case Label:
		_, named := d.named[s]
		return named || citationPattern.MatchString(s)
	case RoundLabel:
		_, known := d.round[s]
		return known
	}
	return false
}

func (d *Registry) normalize(marker string, round bool) string {
	if round {
		if label, ok := d.round[marker]; ok {
			return label
		}
		return marker
	}
	if label, ok := d.named[marker]; ok {
		return label
	}
	if !citationPattern.MatchString(marker) {
		return marker
	}
	id := citationID(marker)
	if !d.retainUnknown && d.Resolve(id) == nil {
		return ""
	}
	return "[" + id + "]"
}
func (d *Registry) Clean(text string) (string, int) {
	invalid := 0
	out := (&Scanner{registry: d}).feed(text, true, func(m string, r bool) string {
		normalized := d.normalize(m, r)
		if normalized == "" {
			invalid++
		}
		return normalized
	})
	return out, invalid
}
func DiscardIncomplete(text string) string {
	return new(Scanner).feed(text, true, func(m string, _ bool) string { return m })
}
func scanMarkers(text string, visit func(string)) string {
	return new(Scanner).feed(text, true, func(m string, round bool) string {
		if !round && citationPattern.MatchString(m) {
			visit(citationID(m))
			return ""
		}
		return m
	})
}
func ContainsMarker(text string) bool {
	found := false
	scanMarkers(text, func(string) { found = true })
	return found
}
func WithoutDocumentMarkers(text string) string { return scanMarkers(text, func(string) {}) }

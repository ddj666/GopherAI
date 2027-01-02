package response

import (
	"GopherAI/internal/agent/citation"

	"strings"
	"unicode"
	"unicode/utf8"
)

// MarkdownLine classifies complete lines with the same fence and link
// state as citation delivery. Only prose can contain control messages.
type MarkdownLine struct {
	scanner citation.Scanner
}

func (m *MarkdownLine) Inspect(line string) (plain string, literal bool) {
	var visible strings.Builder
	protected := false
	_ = m.scanner.Scan(line+"\n", false, func(span string, kind citation.SpanKind) error {
		switch kind {
		case citation.Literal, citation.Link:
			protected = true
		default:
			visible.WriteString(span)
		}
		return nil
	})
	s := strings.TrimSpace(visible.String())
	return s, protected && s == ""
}

// A protected span has a position even when its payload is opaque.
// Keep the offsets relative to the unmodified input, including UTF-8.
func scanInline(raw string, visit func(rawRange, citation.SpanKind)) {
	var scanner citation.Scanner
	pos := 0
	_ = scanner.Scan(raw, true, func(s string, k citation.SpanKind) error {
		end := pos + len(s)
		visit(rawRange{pos, end}, k)
		pos = end
		return nil
	})
}

// TableCells preserves escaped pipes and pipes in code or link destinations.
// A one-column row still has table syntax.
func TableCells(line string) []string {
	if len(line) < 2 || line[0] != '|' || line[len(line)-1] != '|' {
		return nil
	}
	body := line[1 : len(line)-1]
	if !strings.ContainsAny(body, "\\`[~") {
		return strings.Split(body, "|")
	}
	// Count only to reserve bounded storage. The scanner still decides
	// which pipes are real delimiters, including inside Markdown links.
	cells := make([]string, 0, min(32, 1+strings.Count(body, "|")))
	start := 0
	scanInline(body, func(span rawRange, k citation.SpanKind) {
		if k == citation.Prose {
			s, pos := span.text(body), span.start
			escaped := false
			for i, c := range s {
				if c == '|' && !escaped {
					cells = append(cells, body[start:pos+i])
					start = pos + i + 1
				}
				escaped = c == '\\' && !escaped
			}
		}
	})
	return append(cells, body[start:])
}

// emphasisRanges is used for comparison only. Retain original byte ranges
// rather than normalizing the delivered text. Only pair runs on a complete
// prose span; never join across a protected code or link boundary.
func emphasisRanges(s string) []rawRange {
	if !strings.ContainsAny(s, "*_") {
		return nil
	}
	marks := make([]rawRange, 0, 4)
	stack := make([]int, 0, 2)
	for i := 0; i < len(s); {
		ch := s[i]
		if ch == '\\' {
			i += 2
			continue
		}
		if ch != '_' && ch != '*' {
			i++
			continue
		}
		j := i + 1
		for j < len(s) && s[j] == ch {
			j++
		}
		left, _ := utf8.DecodeLastRuneInString(s[:i])
		right, _ := utf8.DecodeRuneInString(s[j:])
		open := j < len(s) && !unicode.IsSpace(right)
		close := i > 0 && !unicode.IsSpace(left)
		if ch == '_' && (unicode.IsLetter(left) || unicode.IsDigit(left)) && (unicode.IsLetter(right) || unicode.IsDigit(right)) {
			i = j
			continue
		}
		if n := len(stack); n > 0 && close && s[marks[stack[n-1]].start:marks[stack[n-1]].end] == s[i:j] {
			stack = stack[:n-1]
			marks = append(marks, rawRange{i, j})
		} else if open {
			stack = append(stack, len(marks))
			marks = append(marks, rawRange{i, j})
		}
		i = j
	}
	if len(marks) == len(stack) {
		return nil
	}
	for _, k := range stack {
		marks[k].end = marks[k].start
	}
	return marks
}

func emphasisView(s string) string {
	marks := emphasisRanges(s)
	if len(marks) == 0 {
		return s
	}
	var view strings.Builder
	view.Grow(len(s))
	prev := 0
	for _, m := range marks {
		view.WriteString(s[prev:m.start])
		prev = m.end
	}
	view.WriteString(s[prev:])
	return view.String()
}

// A single paired wrapper around a statement belongs to that statement.
// A pair around the label alone is handled by labelEnvelope.
func wrappedStatement(s string) (string, bool) {
	if len(s) < 3 || (s[0] != '*' && s[0] != '_') || s[len(s)-1] != s[0] {
		return "", false
	}
	marks := emphasisRanges(s)
	if len(marks) != 2 || marks[0].start != 0 || marks[1].end != len(s) {
		return "", false
	}
	return s[marks[0].end:marks[1].start], true
}

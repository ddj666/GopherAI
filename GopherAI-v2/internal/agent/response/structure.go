package response

import (
	"regexp"
	"strings"
)

// Only peel leading containers. Body is a slice of the original line;
// a comparison view must never be used to index the delivered bytes.
type lineBody struct {
	text  string
	depth int
	item  bool
}

func containers(raw string) lineBody {
	b := lineBody{text: strings.TrimSpace(raw)}
	for b.text != "" {
		if rest, ok := strings.CutPrefix(b.text, ">"); ok {
			b.depth++
			b.text = strings.TrimSpace(rest)
			continue
		}
		if rest := listBody(b.text); rest != b.text {
			b.item = true
			b.text = rest
			continue
		}
		break
	}
	return b
}

// The returned text still points into the raw input. Only the display
// comparison may strip markup or decode character references.
func contentBody(raw string) string {
	body, _ := containers(raw).heading()
	return body
}
func visibleBody(raw string) string {
	return strings.TrimSpace(visibleProse(contentBody(raw)))
}

// The layout and history scanners track their own streaming position but
// must agree about structural boundaries. Inspect only trimmed lines.
func endsTable(s string) bool {
	_, heading := containers(s).heading()
	return s == "" || heading || strings.HasPrefix(s, ">") || listBody(s) != s || strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~") || JSONStart(s)
}

// rawRange indexes the original UTF-8 string, never a normalized view.
type rawRange struct{ start, end int }

func (r rawRange) text(s string) string { return s[r.start:r.end] }

// List markers are layout, not part of a quoted passage or a measurement.
var ordered = regexp.MustCompile(`^[0-9]{1,9}[.)、]\s+`)

func listBody(s string) string {
	if len(s) > 1 && (s[0] == '-' || s[0] == '*' || s[0] == '+') && (s[1] == ' ' || s[1] == '\t') {
		s = s[2:]
	} else if len(s) > 0 && s[0] >= '0' && s[0] <= '9' {
		loc := ordered.FindStringIndex(s)
		if loc == nil {
			return s
		}
		s = s[loc[1]:]
	} else {
		return s
	}
	// GFM checkboxes belong to either list marker, never to plain prose.
	s = strings.TrimSpace(s)
	if len(s) > 3 && s[0] == '[' && s[2] == ']' && (s[1] == ' ' || s[1] == 'x' || s[1] == 'X') && (s[3] == ' ' || s[3] == '\t') {
		s = s[4:]
	}
	return strings.TrimSpace(s)
}

// An ATX heading opens only at a block boundary and needs whitespace.
// Keep the marker in the raw range, including inside quotes and lists.
func (b lineBody) heading() (string, bool) {
	s := b.text
	n := 0
	for n < len(s) && n < 6 && s[n] == '#' {
		n++
	}
	if n == 0 || n == len(s) || (s[n] != ' ' && s[n] != '\t') {
		return s, false
	}
	return strings.TrimSpace(s[n:]), true
}

// The comparison body is never used for slicing the delivered string.
func statementBody(piece string, adjacent bool) (string, int) {
	gap := 0
	if adjacent {
		gap = joiner(piece)
	}
	return contentBody(strings.TrimLeft(strings.TrimSpace(piece[gap:]), "，,；;。 ")), gap
}

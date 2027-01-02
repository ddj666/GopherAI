package response

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/evidence"
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Run only on complete prose spans. The scanner and table parser own the
// original byte ranges. No offsets from this comparison view reach the writer.
var entity = regexp.MustCompile(`&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[a-zA-Z][a-zA-Z0-9]{1,31});`)

const numericGaps = "\u200b\u200c\u200d\u2060\ufeff\u00ad"

func visibleText(s string) string {
	if strings.Contains(s, "&") {
		s = entity.ReplaceAllStringFunc(s, html.UnescapeString)
	}
	if strings.IndexByte(s, 0xef) >= 0 { // fast path for ordinary ASCII
		s = strings.Map(func(r rune) rune {
			if '０' <= r && r <= '９' {
				return '0' + r - '０'
			}
			return r
		}, s)
	}
	if strings.ContainsAny(s, numericGaps) {
		var out strings.Builder
		for len(s) > 0 {
			i := strings.IndexAny(s, numericGaps)
			if i < 0 {
				out.WriteString(s)
				break
			}
			out.WriteString(s[:i])
			tail := strings.TrimLeft(s[i:], numericGaps)
			digit := func(b byte) bool { return b >= '0' && b <= '9' }
			if !(i > 0 && digit(s[i-1]) || len(tail) > 0 && digit(tail[0])) {
				out.WriteString(s[i : len(s)-len(tail)])
			}
			s = tail
		}
		s = out.String()
	}
	return s
}
func visibleProse(s string) string { return visibleText(emphasisView(s)) }

// Standalone labels cannot certify a numeric neighbour. Complete statements
// are checked independently, with the original bytes of accepted cells.
func orphanCell(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	if s[0] == '[' && strings.Contains(s, "[D") {
		return strings.TrimSpace(citation.WithoutDocumentMarkers(s)) == ""
	}
	if b := s[0]; b < 128 && (b < '0' || b > '9') && !strings.ContainsRune("*_+-.&", rune(b)) {
		return false
	}
	return evidence.Scalar(visibleProse(s))
}

// Return the display rune and its width in the original string. Only
// complete single-rune entities can act as a boundary.
func edgeRune(s string) (rune, int) {
	if len(s) > 0 && s[0] == '&' {
		if m := entity.FindStringIndex(s[:min(len(s), 34)]); m != nil && m[0] == 0 {
			value := html.UnescapeString(s[:m[1]])
			ch, n := utf8.DecodeRuneInString(value)
			if n == len(value) {
				return ch, m[1]
			}
			return utf8.RuneError, m[1]
		}
	}
	return utf8.DecodeRuneInString(s)
}

func skipSpace(s string) string {
	for len(s) > 0 {
		ch, n := edgeRune(s)
		if !unicode.IsSpace(ch) {
			break
		}
		s = s[n:]
	}
	return s
}

func trailingEntity(s string) int {
	if strings.HasSuffix(s, ";") {
		start := max(0, len(s)-34)
		if at := strings.LastIndexByte(s[start:], '&'); at >= 0 {
			at += start
			if _, n := edgeRune(s[at:]); n == len(s)-at {
				return at
			}
		}
	}
	return -1
}

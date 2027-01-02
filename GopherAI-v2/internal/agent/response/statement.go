package response

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/tool"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Recognize a potential separator structurally. Only a following field or
// citation makes it a statement break. Keep internal numeric punctuation.
func statementSeparator(s string, i, end int, ch rune) bool {
	if ch == '.' {
		next, _ := utf8.DecodeRuneInString(s[end:])
		return unicode.IsSpace(next)
	}
	if ch == ',' && groupComma(s, i) {
		return false
	}
	if ch == '_' || ch == '*' || ch == '\\' || ch == '#' || ch == '`' || ch == '[' || ch == ']' {
		return false
	}
	if ch == '-' || ch == '+' || ch == '−' || ch == '/' || ch == '／' {
		next, _ := utf8.DecodeRuneInString(s[end:])
		if unicode.IsDigit(next) {
			return false
		}
	}
	return unicode.IsPunct(ch) || unicode.IsSymbol(ch)
}

func labelEnvelope(s string, start, end int) rawRange {
	left, right := citation.LabelEnvelope(s, start, end)
	return rawRange{left, right}
}

// An edge label may authorize a whole compound statement only when the
// source contains the full statement or supports every bound assignment.
// For any mismatch fall back to checking the individual claims.
func completeCompound(line string, refs *citation.Registry, route tool.Routing, facts []evidence.Fact) bool {
	if !multipleAssignments(line) || strings.Count(line, "[") != 1 || strings.ContainsAny(line, "`\\") {
		return false
	}
	s := line
	start, end := strings.Index(s, "[D"), strings.IndexByte(s, ']')
	if start < 0 || end <= start {
		return false
	}
	marker := s[start : end+1]
	if !refs.IsDocumentLabel(marker, citation.Label) {
		return false
	}
	var body string
	envelope := labelEnvelope(s, start, end+1)
	if envelope.start == 0 {
		body = s[envelope.end:]
	} else if envelope.end == len(s) {
		body = s[:envelope.start]
	} else {
		return false
	}
	ref := refs.Resolve(marker[1 : len(marker)-1])
	if ref == nil {
		return false
	}
	body = strings.TrimSpace(body)
	if !CompleteStatement(ref.Excerpt, body) && !boundValues(body, ref, route.Text, facts) || route.Unbacked(ref.Excerpt, body) {
		return false
	}
	// A marker-shaped link must not be promoted to a source label.
	var scan citation.Scanner
	found := false
	_ = scan.Scan(s, true, func(token string, kind citation.SpanKind) error {
		if kind == citation.Label && token == marker {
			found = true
		}
		return nil
	})
	return found
}

// Only offsets in the original span are returned. A complete entity is
// consumed once, so its terminating semicolon never ends a sentence.
func sentenceBoundary(s string, last bool) rawRange {
	const stops = "。！？；;!?"
	if !strings.Contains(s, "&") {
		var i int
		if last {
			i = strings.LastIndexAny(s, stops)
		} else {
			i = strings.IndexAny(s, stops)
		}
		if i < 0 {
			return rawRange{-1, -1}
		}
		_, n := utf8.DecodeRuneInString(s[i:])
		return rawRange{i, i + n}
	}
	cut := rawRange{-1, -1}
	for i := 0; i < len(s); {
		ch, n := edgeRune(s[i:])
		if strings.ContainsRune(stops, ch) {
			cut = rawRange{i, i + n}
			if !last {
				return cut
			}
		}
		i += n
	}
	return cut
}

// A separator between two citations belongs to neither assertion. Keep
// the original bytes if both survive. Signs and decimal starts are data.
func joiner(s string) int {
	t := skipSpace(s)
	ch, n := edgeRune(t)
	// Never drop a unit, modifier or arithmetic sign next to a source.
	// Delimiters at label edges have no following assignment to disambiguate them.
	if n == 0 || !strings.ContainsRune("、,，。；;!?！？./／|&", ch) && (!unicode.Is(unicode.Pd, ch) || ch == '-') {
		return 0
	}
	if ch == '.' && len(t) == n || statementSeparator(t, 0, n, ch) {
		return len(s) - len(skipSpace(t[n:]))
	}
	return 0
}

func beforeLabel(s string) int {
	t := strings.TrimRightFunc(s, unicode.IsSpace)
	_, n := utf8.DecodeLastRuneInString(t)
	for {
		at := trailingEntity(t)
		if at < 0 {
			break
		}
		ch, _ := edgeRune(t[at:])
		if !unicode.IsSpace(ch) {
			n = len(t) - at
			break
		}
		t = strings.TrimRightFunc(t[:at], unicode.IsSpace)
		_, n = utf8.DecodeLastRuneInString(t)
	}
	if n > 0 && joiner(t[len(t)-n:]) > 0 {
		return len(t) - n
	}
	return len(s)
}

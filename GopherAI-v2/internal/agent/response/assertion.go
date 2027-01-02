package response

import (
	"GopherAI/internal/agent/evidence"
	"strings"
	"unicode"
	"unicode/utf8"
)

func multipleAssignments(s string) bool {
	seen := false
	for _, ch := range s {
		switch ch {
		case '=', '＝', ':', '：':
			if seen {
				return true
			}
			seen = true
		}
	}
	return false
}

// A boundary is provisional until another field and assignment follow.
// Return offsets into the original prose. Numbers, clock pairs and URL
// components do not by themselves establish a second field.
func assignmentBreaks(s string, visit func(int, int) bool) {
	if !multipleAssignments(s) {
		return
	}
	value := -1
	var gap rawRange
	scalarEnd := false
	firstGap := true
	for offset := 0; offset < len(s); {
		i := offset
		ch, n := edgeRune(s[i:])
		end := i + n
		offset = end
		switch ch {
		case '=', '＝', ':', '：':
			if gap.end > value && value >= 0 {
				field := strings.TrimSpace(s[gap.end:i])
				if field != "" && !evidence.Scalar(field) && visit(gap.start, gap.end) {
					return
				}
			}
			value = end
			scalarEnd = false
			firstGap = true
		case '？', '?':
			// Preserve a previously delimited scalar until the next assignment.
			if !scalarEnd {
				value = -1
			}
		case '。', '！', '；', ';', '!', '\n':
			value = -1
		default:
			if scalarEnd || value < 0 || i == value || !statementSeparator(s, i, end, ch) {
				continue
			}
			// Once a complete scalar precedes the separator, punctuation
			// inside the following field must not move that boundary.
			// Links and code are excluded by the prose scanner, not by
			// rejecting a slash or hash anywhere inside a field name.
			if firstGap && strings.TrimSpace(s[value:i]) != "" {
				firstGap = false
				scalarEnd = evidence.Scalar(s[value:i])
			}
			gap = rawRange{i, end}
		}
	}
}

func groupComma(s string, i int) bool {
	return i > 0 && i+1 < len(s) && s[i-1] >= '0' && s[i-1] <= '9' && s[i+1] >= '0' && s[i+1] <= '9'
}

// Scan every independent assertion. Never convert a numeric lexeme to a float.
func scalarAssertion(body string) bool {
	if strings.ContainsAny(body, "?？") && multipleAssignments(body) && scalarPart(body) {
		return true
	}
	for part := range clauses(body) {
		if scalarPart(part) {
			return true
		}
	}
	return false
}

func clauses(body string) func(func(string) bool) {
	return func(yield func(string) bool) {
		start := 0
		for i, ch := range body {
			if strings.ContainsRune("。！？；;!?，、\n", ch) || ch == ',' && !groupComma(body, i) {
				if !yield(body[start:i]) {
					return
				}
				start = i + utf8.RuneLen(ch)
			}
		}
		yield(body[start:])
	}
}
func scalarPart(part string) bool {
	start, found := 0, false
	assignmentBreaks(part, func(end, next int) bool {
		found = scalarClause(part[start:end])
		start = next
		return found
	})
	return found || scalarClause(part[start:])
}

func scalarClause(s string) bool {
	if i := strings.IndexAny(s, "(（"); i > 0 && scalarValue(s[:i]) {
		return true
	}
	return scalarValue(s)
}
func scalarValue(s string) bool {
	start := 0
	paired := false
	for i, ch := range s {
		switch ch {
		case '=', '＝', ':', '：':
			// A numeric pair can be a clock or ratio, even after a field name.
			paired = (ch == ':' || ch == '：') && evidence.Scalar(s[start:i])
			start = i + utf8.RuneLen(ch)
		}
	}
	return !paired && evidence.Scalar(s[start:])
}

func requiresNumericEvidence(s string) bool {
	return numericEvidence(s, false)
}

func numericEvidence(s string, cited bool) bool {
	if !strings.ContainsAny(s, "0123456789") {
		return false
	}
	if evidence.HasQuantity(s) || scalarAssertion(s) {
		return true
	}
	// In a cited claim a final scalar can itself be the attributed value.
	// Keep unrelated prose and identifiers outside this stricter boundary.
	if cited {
		tail := strings.TrimRight(s, " 。")
		if j := strings.LastIndexFunc(tail, func(ch rune) bool { return unicode.IsSpace(ch) || ch == '是' || ch == '为' }); j >= 0 {
			_, w := utf8.DecodeRuneInString(tail[j:])
			return evidence.Scalar(tail[j+w:])
		}
	}
	return false
}

// Check the prose to the left of an opaque field using exactly the
// scalar rules used for ordinary fields. Never open the field itself.
func followsAssignmentSeparator(before, after string) bool {
	next, _ := edgeRune(skipSpace(after))
	if !strings.ContainsRune("=:＝：", next) {
		return false
	}
	s := strings.TrimRightFunc(before, unicode.IsSpace)
	ch, n := utf8.DecodeLastRuneInString(s)
	if n == 0 || !statementSeparator(s, len(s)-n, len(s), ch) {
		return false
	}
	return requiresNumericEvidence(contentBody(s[:len(s)-n]))
}

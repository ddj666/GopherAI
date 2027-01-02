package evidence

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var decimal = regexp.MustCompile("^[+-]?[0-9]{1,32}([.][0-9]{1,16})?$")
var numeric = regexp.MustCompile("[+−-]?[0-9]+(,[0-9]+)*([.][0-9]+)?")
var divisorPrefix = regexp.MustCompile("^" + numeric.String())
var grouped = regexp.MustCompile("^[+-]?[0-9]{1,3}(,[0-9]{3})+([.][0-9]+)?$")
var latinUnit = regexp.MustCompile("^[a-zA-Z%％‰°℃℉μ²³￥$€·]+(/[a-zA-Z²³]+)*")

// Connectives delimit prose after the literal unit. They never choose the operation.
var connector = regexp.MustCompile("^(加上?|减去?|乘以?|除以?|占|和|与|为|是|再|的|等于|分别|比|是多少|有|或|到|至|及|相差|相比|求|计算|取|算|还有|增加|减少|变为|对比|合计|平均|共)")

type Span struct{ Start, End int }
type numberSpan struct{ Value, Unit Span }

func HasNumber(text, value, unit string) bool { return len(numbers(text, value, unit, nil)) > 0 }

// HasQuantity identifies an explicit numeric token followed by a unit.
// Do not classify numbering, bare IDs or decimal punctuation as measurements.
func HasQuantity(text string) bool {
	for _, span := range numeric.FindAllStringIndex(text, -1) {
		if span[0] > 0 && strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_.", rune(text[span[0]-1])) {
			continue
		}
		tail := strings.TrimLeftFunc(text[span[1]:], unicode.IsSpace)
		next, _ := utf8.DecodeRuneInString(tail)
		// Treat an adjoining Unicode word as a possible quantity suffix, without
		// inferring a unit or interpreting the word. Ordinal list layout is removed
		// by the caller. An embedded identifier isn't a standalone scalar.
		if latinUnit.MatchString(tail) || unicode.IsLetter(next) {
			return true
		}
	}
	return false
}

// SignedDecimal changes only the leading sign of a numeric token.
// Byte positions always refer to the unmodified source.
func SignedDecimal(s string) string {
	if tail, ok := strings.CutPrefix(s, "−"); ok {
		return "-" + tail
	}
	return s
}

const horizontal = " \t\u00a0\u3000"

// SourceDecimal permits horizontal layout only in source text, not tool arguments.
func SourceDecimal(s string) string {
	if s == "" || s[0] != '-' && !strings.HasPrefix(s, "−") || len(s) > 1 && s[0] == '-' && s[1] >= '0' && s[1] <= '9' {
		return s
	}
	_, w := utf8.DecodeRuneInString(s)
	return "-" + strings.TrimLeft(s[w:], horizontal)
}

// Check the exact label ending at the left token. locate still requires
// a unique field or subject in this clause before the fact can be used.
func labelContains(text string, n Span, label string) bool {
	start := n.End - len(label)
	return start >= 0 && start <= n.Start && text[start:n.End] == label
}

func marker(s string) bool {
	return strings.HasPrefix(s, "**") || strings.HasPrefix(s, "__")
}

// The left unit is the source interval up to the operator, independent of
// the requested value. Only paired markers may delimit a number or quantity.
func binarySign(text string, left Span, op, right, end int, binding *Binding, unit string) (binary, valid bool) {
	if left.End == 0 {
		return false, true
	}
	gap := strings.TrimRight(text[left.End:op], horizontal)
	if emphasisStart(text, left.Start, left.End) != left.Start && len(gap) >= 2 {
		// Keep the numeric span intact for arithmetic. A source label may
		// include both markers around its final digits.
		if binding != nil {
			outer := Span{left.Start - 2, left.End + 2}
			if labelContains(text, outer, binding.Field) || labelContains(text, outer, binding.Subject) {
				left = outer
			}
		}
		gap = gap[2:]
	} else if len(gap) >= 2 && emphasisStart(text, left.Start, left.End+len(gap)-2) != left.Start {
		gap = gap[:len(gap)-2]
	}
	gap = strings.TrimLeft(gap, horizontal)
	if len(gap) >= 4 && marker(gap) && strings.HasSuffix(gap, gap[:2]) {
		gap = gap[2 : len(gap)-2]
	}
	if gap == "" {
		if binding != nil && (labelContains(text, left, binding.Field) || labelContains(text, left, binding.Subject)) {
			// An unqualified subtraction is ambiguous when its left value is claimed as a label.
			token := text[left.Start:left.End]
			return false, unit != "" && binding.Field != token && binding.Subject != token
		}
		return true, true
	}
	if len(gap) > 32 || !unitMatches(gap, gap) {
		return false, true
	}
	_, matched := quantityUnit(text, right, end, gap, right >= 2 && marker(text[right-2:right]))
	return matched, true
}

// Match against the entire source, never a cropped quote.
func numbers(text, value, unit string, binding *Binding) []numberSpan {
	value = SignedDecimal(value)
	if !decimal.MatchString(value) || len(unit) > 32 {
		return nil
	}
	var found []numberSpan
	var previous Span
	matches := numeric.FindAllStringIndex(text, -1)
	for i, m := range matches {
		left := previous
		previous = Span{}
		a, b := m[0], m[1]
		sign, width := utf8.DecodeRuneInString(text[a:b])
		if sign != '−' && sign != '-' && sign != '+' && a > 0 && (text[a-1] >= 128 || text[a-1] == ' ' || text[a-1] == '\t') {
			prefix := strings.TrimRight(text[:a], horizontal)
			ch, n := utf8.DecodeLastRuneInString(prefix)
			if ch == '−' || ch == '-' {
				a = len(prefix) - n
				sign, width = ch, n
				// An isolated Markdown dash is not a reliable unary sign.
				if left := strings.TrimRight(text[:a], horizontal); ch == '-' && (left == "" || strings.HasSuffix(left, "\n")) {
					continue
				}
			}
		}
		wrapped := a >= 2 && marker(text[a-2:a])
		if wrapped {
			prefix := strings.TrimRight(text[:a-2], horizontal)
			ch, n := utf8.DecodeLastRuneInString(prefix)
			if text[a-2] == '_' && len(prefix) == a-2 && (ch == '_' || unicode.IsDigit(ch) || ch < 128 && unicode.IsLetter(ch)) {
				continue
			}
			if strings.ContainsRune("−-+", ch) {
				// A sign outside the pair must be binary. Keep any sign inside.
				binary, ok := binarySign(text, left, len(prefix)-n, a, b, binding, unit)
				if !ok || !binary {
					continue
				}
			}
		} else if left.End > 0 && (sign == '−' || sign == '-' || sign == '+') {
			binary, ok := binarySign(text, left, a, a, b, binding, unit)
			if !ok {
				continue
			}
			if binary {
				a = b - len(strings.TrimLeft(text[a+width:b], horizontal))
			}
		}
		if a > 0 && !wrapped && strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_.", rune(text[a-1])) {
			continue
		}
		raw := SourceDecimal(text[a:b])
		if strings.Contains(raw, ",") {
			if !grouped.MatchString(raw) {
				continue
			}
			raw = strings.ReplaceAll(raw, ",", "")
		}
		if b+1 < len(text) && text[b] == '.' && text[b+1] >= '0' && text[b+1] <= '9' {
			continue
		}
		if i+1 < len(matches) && decimal.MatchString(raw) {
			previous = Span{a, b}
		}
		if raw != value {
			continue
		}
		if u, ok := quantityUnit(text, a, b, unit, wrapped); ok {
			found = append(found, numberSpan{Span{a, b}, u})
		}
	}
	return found
}

// Compare through layout, but return only the original contiguous unit bytes.
func quantityUnit(text string, a, b int, unit string, wrapped bool) (Span, bool) {
	tail := text[b:]
	if wrapped && emphasisStart(text, a, b) != a {
		tail = tail[2:]
		if len(tail) > 0 && (tail[0] >= '0' && tail[0] <= '9' || decimalContinuation(tail)) {
			return Span{}, false
		}
		wrapped = false
	}
	tail = strings.TrimLeft(tail, horizontal)
	marked := !wrapped && marker(tail)
	if !wrapped && unit == "" && (marked || strings.HasPrefix(tail, "(") || strings.HasPrefix(tail, "（")) {
		return Span{b, b}, parentheticalNote(tail, marked)
	}
	if marked {
		tail = tail[2:]
		a = len(text) - len(tail)
		wrapped = true
	}
	if !unitMatches(tail, unit) {
		return Span{}, false
	}
	u := len(text) - len(tail)
	if unit == "" {
		u = b
	}
	end := u + len(unit)
	outerEnd := end
	if wrapped {
		if emphasisStart(text, a, end) == a {
			return Span{}, false
		}
		outerEnd += 2
	}
	if unit != "" && unitContinuation(text[outerEnd:], unit, wrapped) {
		return Span{}, false
	}
	return Span{u, end}, true
}

// Only inspect a single marked segment in this line and table cell.
// The caller has already checked the opening pair.
func markedPart(s string) (body, rest string) {
	tail := s[2:]
	i := strings.IndexAny(tail, "*_\r\n|")
	if i <= 0 || !strings.HasPrefix(tail[i:], s[:2]) {
		return "", ""
	}
	return tail[:i], tail[i+2:]
}

func parentheticalNote(s string, marked bool) bool {
	var body, rest string
	if marked {
		body, rest = markedPart(s)
	} else {
		i := strings.IndexAny(s, ")）\r\n|")
		if i < 0 {
			return false
		}
		_, width := utf8.DecodeRuneInString(s[i:])
		body, rest = s[:i+width], s[i+width:]
	}
	open, n := utf8.DecodeRuneInString(body)
	close, m := utf8.DecodeLastRuneInString(body)
	if !(open == '(' && close == ')' || open == '（' && close == '）') || len(body) <= n+m {
		return false
	}
	inner := strings.Trim(body[n:len(body)-m], horizontal)
	if strings.ContainsAny(inner, "()（）") {
		return false
	}
	// A single plain word is ambiguous, even when its characters are valid in units.
	explicit := strings.IndexFunc(inner, func(r rune) bool { return !unicode.IsLetter(r) }) >= 0
	for part := range strings.SplitSeq(inner, "/") {
		part = strings.Trim(part, horizontal)
		if part == "" || !unitMatches(part, part) {
			explicit = false
			break
		}
	}
	if explicit {
		return false
	}
	rest = strings.TrimLeft(rest, horizontal)
	if rhs, ok := strings.CutPrefix(rest, "/"); ok {
		return numericDivisor(rhs)
	}
	next, _ := utf8.DecodeRuneInString(rest)
	return !marker(rest) && !unicode.IsDigit(next) && !decimalContinuation(rest) && unitMatches(rest, "")
}

func decimalContinuation(s string) bool {
	return len(s) > 1 && (s[0] == '.' || s[0] == ',') && s[1] >= '0' && s[1] <= '9'
}

// The calculator validates the actual operand separately against the source.
func numericDivisor(rhs string) bool {
	rhs = strings.TrimLeft(rhs, horizontal)
	marked := marker(rhs)
	if marked {
		rhs, _ = markedPart(rhs)
	}
	num := divisorPrefix.FindString(rhs)
	suffix := rhs[len(num):]
	return num != "" && (!marked || unitMatches(suffix, suffix))
}

// Inspect the suffix without joining disjoint unit spans.
func unitContinuation(rest, unit string, wrapped bool) bool {
	if rest == "" {
		return false
	}
	tail := strings.TrimLeft(rest, horizontal)
	adjacent := len(rest) == len(tail)
	marked := marker(tail)
	if marked {
		tail, _ = markedPart(tail)
	}
	if rhs, ok := strings.CutPrefix(tail, "/"); ok {
		return !numericDivisor(rhs)
	}
	if !adjacent || !wrapped && !marked {
		return false
	}
	next, _ := utf8.DecodeRuneInString(tail)
	last, _ := utf8.DecodeLastRuneInString(unit)
	return unicode.IsDigit(next) || latinUnit.MatchString(tail) || unicode.Is(unicode.Han, last) && unicode.Is(unicode.Han, next) && !connector.MatchString(tail)
}

func unitMatches(tail, unit string) bool {
	if !strings.HasPrefix(tail, unit) || strings.HasPrefix(unit, "/") || strings.HasSuffix(unit, "/") || strings.Contains(unit, "//") {
		return false
	}
	if latin := latinUnit.FindString(tail); latin != "" {
		rest := tail[len(latin):]
		if strings.HasPrefix(rest, "/") && strings.HasPrefix(unit, latin+"/") {
			return unitMatches(rest[1:], unit[len(latin)+1:])
		}
		next, _ := utf8.DecodeRuneInString(rest)
		return latin == unit && next != '/' && !unicode.IsDigit(next)
	}
	for _, r := range unit {
		if !unicode.Is(unicode.Han, r) && r != '/' {
			return false
		}
	}
	rest := tail[len(unit):]
	r, _ := utf8.DecodeRuneInString(rest)
	if unit != "" && (r == '/' || unicode.IsDigit(r) || latinUnit.MatchString(rest)) {
		return false
	}
	if unit != "" && connector.FindString(tail) == unit {
		return false
	}
	return !unicode.Is(unicode.Han, r) || connector.MatchString(rest)
}
func hasNumberIn(text, excerpt, value, unit string) bool {
	for _, n := range numbers(text, value, unit, nil) {
		for off := max(0, n.Value.Start-len(excerpt)+1); off <= n.Value.Start; {
			i := strings.Index(text[off:], excerpt)
			if i < 0 {
				break
			}
			start := off + i
			if start <= n.Value.Start && n.Unit.End <= start+len(excerpt) {
				return true
			}
			off = start + 1
		}
	}
	return false
}

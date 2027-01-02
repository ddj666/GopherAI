package evidence

import (
	"GopherAI/internal/domain/chat"
	"strings"
	"unicode/utf8"
)

// Byte ranges are relative to the registered passage, never model coordinates.
// A nil range is represented by an empty span. Header/filename metadata
// is not part of the passage and cannot supply a value.
type Location struct{ Quote, SubjectQuote, Subject, Field, Value, Unit Span }

func uniqueSpan(s, key string, offset int) Span {
	i := strings.Index(s, key)
	if key == "" || i < 0 || strings.LastIndex(s, key) != i {
		return Span{}
	}
	return Span{offset + i, offset + i + len(key)}
}

// Match whole ASCII identifiers without imposing word separators on Han text.
func identifierSpan(s, key string, offset int) Span {
	span := uniqueSpan(s, key, offset)
	if span.End == 0 {
		return span
	}
	id := func(c byte) bool {
		return c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_'
	}
	a, b := span.Start-offset, span.End-offset
	if a > 0 && id(key[0]) && id(s[a-1]) || b < len(s) && id(key[len(key)-1]) && id(s[b]) {
		return Span{}
	}
	return span
}

// Only the comparison boundary moves. Stored offsets always exclude markup.
func emphasisStart(text string, start, end int) int {
	if start < 2 || end+2 > len(text) {
		return start
	}
	mark := text[start-2 : start]
	if (mark == "**" || mark == "__") && text[end:end+2] == mark {
		return start - 2
	}
	return start
}

func locate(ref chat.Citation, b Binding) (Location, Status, error) {
	text := ref.Excerpt
	loc := Location{Quote: uniqueSpan(text, b.Excerpt, 0)}
	if b.Kind == "number" {
		for _, n := range numbers(text, b.Value, b.Unit, &b) {
			if n.Value.Start >= loc.Quote.Start && n.Unit.End <= loc.Quote.End {
				if loc.Value.End > 0 {
					return Location{}, Candidate, nil
				}
				loc.Value, loc.Unit = n.Value, n.Unit
			}
		}
		if loc.Value.End == 0 {
			if loc.Quote.End == 0 && hasNumberIn(text, b.Excerpt, b.Value, b.Unit) {
				return loc, Candidate, nil
			}
			return loc, Missing, ErrIncompleteNumber
		}
	} else {
		loc.Value = uniqueSpan(b.Excerpt, b.Value, loc.Quote.Start)
	}
	if loc.Quote.End == 0 || loc.Value.End == 0 {
		return loc, Candidate, nil
	}
	start, end := clauseRange(text, loc.Value)
	block := text[start:end]
	loc.Subject = identifierSpan(block, b.Subject, start)
	loc.Field = identifierSpan(block, b.Field, start)
	// Keep underscores inside identifiers. Only an entire paired field may
	// use the inner span, and the wrapper itself must be a separate token.
	if b.Kind == "number" && loc.Field.End == 0 && strings.Contains(block, "__") {
		wrap := identifierSpan(block, "__"+b.Field+"__", start)
		if wrap.End != 0 && strings.Count(block, b.Field) == 1 {
			loc.Field = Span{wrap.Start + 2, wrap.End - 2}
		}
	}
	if b.SubjectEvidence != "" {
		loc.SubjectQuote = uniqueSpan(text, b.SubjectEvidence, 0)
		sq := loc.SubjectQuote
		if sq.End == 0 || loc.Field.End == 0 || loc.Field.Start < loc.Quote.Start || loc.Field.End > loc.Quote.End ||
			strings.ContainsAny(b.SubjectEvidence+b.ValueEvidence, "\r\n|") {
			return loc, Candidate, nil
		}
		// A separate qualifier can only precede an unlabelled field in the
		// same sentence. Never infer ownership across a row or another subject.
		if loc.Subject.End == 0 {
			if sq.End > start || strings.TrimSpace(block[:loc.Field.Start-start]) != "" {
				return loc, Candidate, nil
			}
			prev, prevEnd := clauseRange(text, sq)
			if prevEnd > start || strings.Trim(text[prevEnd:start], " \t，,") != "" || strings.ContainsAny(text[prev:prevEnd], "|\r\n。！？；;，,") ||
				strings.ContainsAny(text[prevEnd:start], "\r\n") {
				return loc, Candidate, nil
			}
			loc.Subject = identifierSpan(text[prev:prevEnd], b.Subject, prev)
			if loc.Subject.End == 0 || strings.Trim(text[prev:loc.Subject.Start], " \t-*#>") != "" {
				return loc, Candidate, nil
			}
		}
		if loc.Subject.Start < sq.Start || loc.Subject.End > sq.End {
			return loc, Candidate, nil
		}
	}
	if b.Subject != "" && loc.Subject.End == 0 {
		if strings.Contains(text, b.Subject) || identifierSpan(ref.Heading, b.Subject, 0).End == 0 {
			return loc, Candidate, nil
		}
		// A section heading can qualify an unlabelled field, but not override
		// a competing row label or a table record.
		if loc.Field.End == 0 || strings.Trim(block[:loc.Field.Start-start], " \t-*#>") != "" {
			return loc, Candidate, nil
		}
	}
	if strings.Count(block, "|") >= 2 {
		// Only accept a field from the same table column. Do not borrow a
		// header across a blank line or a second table.
		column := strings.Count(block[:loc.Value.Start-start], "|")
		if strings.Contains(text[loc.Value.Start:loc.Value.End], "|") {
			return loc, Candidate, nil
		}
		if b.Kind == "number" {
			cell := strings.Split(block, "|")[column]
			if len(numeric.FindAllStringIndex(cell, 2)) != 1 {
				return loc, Candidate, nil
			}
		}
		pos := start
		for pos > 0 && text[pos-1] == '\n' {
			prev := strings.LastIndex(text[:pos-1], "\n") + 1
			row := text[prev : pos-1]
			if !strings.Contains(row, "|") {
				break
			}
			if strings.Trim(row, "-: |\t\r") == "" && prev > 0 {
				if !strings.Contains(row, "-") || strings.Count(row, "|") != strings.Count(block, "|") {
					return loc, Candidate, nil
				}
				h := strings.LastIndex(text[:prev-1], "\n") + 1
				header := text[h : prev-1]
				if strings.Count(header, "|") != strings.Count(block, "|") {
					return loc, Candidate, nil
				}
				cell := strings.Split(header, "|")[column]
				if strings.TrimSpace(cell) != b.Field {
					return loc, Candidate, nil
				}
				loc.Field = identifierSpan(header, b.Field, h)
				if loc.Field.End == 0 {
					return loc, Candidate, nil
				}
				return loc, Confirmed, nil
			}
			pos = prev
		}
		return loc, Candidate, nil
	}
	if b.Kind == "text" && identifierSpan(block, b.Value, start) != loc.Value {
		return loc, Candidate, nil
	}
	// Missing labels do not become more reliable by disappearing from unrelated rows.
	if loc.Field.End == 0 && (strings.TrimSpace(ref.Heading) != b.Field || strings.Contains(block, "|")) {
		return loc, Candidate, nil
	}
	if b.Kind == "number" {
		// Anchor the separator to the registered value, never to a clipped quote.
		valueStart := emphasisStart(text, loc.Value.Start, loc.Unit.End)
		if valueStart == loc.Value.Start && loc.Unit.Start > loc.Value.End {
			valueStart = emphasisStart(text, loc.Value.Start, loc.Value.End)
		}
		if valueStart < start {
			return loc, Candidate, nil
		}
		before := strings.TrimSpace(text[start:valueStart])
		if strings.HasSuffix(before, "**") || strings.HasSuffix(before, "__") {
			// A closing field marker can precede an unlabelled value.
			outer := emphasisStart(text, loc.Field.Start, loc.Field.End)
			if outer == loc.Field.Start || !strings.HasSuffix(before, text[outer:loc.Field.End+2]) {
				return loc, Candidate, nil
			}
		}
		sep, w := utf8.DecodeLastRuneInString(before)
		if strings.ContainsRune("=＝:：为是", sep) {
			key := strings.TrimSpace(before[:len(before)-w])
			if strings.ContainsRune("=＝:：", sep) {
				// One non-numeric colon prefix can introduce the assignment.
				if i := strings.IndexAny(key, ":："); i >= 0 {
					_, width := utf8.DecodeRuneInString(key[i:])
					if strings.ContainsAny(key[:i], "=＝") || Scalar(key[:i]) {
						return loc, Candidate, nil
					}
					key = strings.TrimSpace(key[i+width:])
				}
				if strings.ContainsAny(key, "=＝:：") {
					return loc, Candidate, nil
				}
			}
			fieldStart := loc.Field.Start
			// An exact source identifier may itself end in underscores.
			literal := loc.Field.End != 0 && strings.HasSuffix(b.Field, "__") && strings.HasSuffix(key, b.Field)
			if !literal && (strings.HasSuffix(key, "**") || strings.HasSuffix(key, "__")) {
				fieldStart = emphasisStart(text, loc.Field.Start, loc.Field.End)
				if fieldStart < start || fieldStart == loc.Field.Start || !strings.HasSuffix(key, text[fieldStart:loc.Field.End+2]) {
					return loc, Candidate, nil
				}
				key = key[:len(key)-len(b.Field)-4] + b.Field
			}
			// For prose, require both declared spans in order in the original quote.
			// The entire gap must be layout or a single structural particle.
			prose := sep == '为' || sep == '是'
			declared := prose && b.Subject != "" && loc.Subject.End > 0 && fieldStart >= loc.Subject.End &&
				loc.Subject.Start >= loc.Quote.Start && loc.Field.End <= loc.Quote.End &&
				strings.HasPrefix(key, b.Subject) && strings.HasSuffix(key, b.Field) &&
				subjectSeparator(text[loc.Subject.End:fieldStart])
			if !declared && (!prose || strings.HasSuffix(key, b.Field)) {
				if key != b.Field &&
					(b.Subject == "" || key != b.Subject+" "+b.Field && key != b.Subject+b.Field) {
					return loc, Candidate, nil
				}
			}
		}
		// In an unstructured row require a unique local measurement. Ignore
		// digits belonging to the subject or the field itself (e.g. F1).
		for _, m := range numeric.FindAllStringIndex(block, -1) {
			// A trailing parenthetical qualification is outside the value slot.
			before := block[:m[0]]
			if start+m[0] >= loc.Unit.End && (strings.LastIndex(before, "（") > strings.LastIndex(before, "）") && strings.Contains(block[m[1]:], "）") || strings.LastIndex(before, "(") > strings.LastIndex(before, ")") && strings.Contains(block[m[1]:], ")")) {
				continue
			}
			a, z := m[0]+start, m[1]+start
			if a >= loc.Value.Start && z <= loc.Value.End || a >= loc.Subject.Start && z <= loc.Subject.End || a >= loc.Field.Start && z <= loc.Field.End {
				continue
			}
			return loc, Candidate, nil
		}
	}
	return loc, Confirmed, nil
}

func subjectSeparator(gap string) bool {
	gap = strings.Trim(gap, horizontal)
	return gap == "" || gap == "的"
}

func clauseRange(s string, value Span) (int, int) {
	if row := strings.LastIndexByte(s[:value.Start], '\n') + 1; row < len(s) {
		last := strings.IndexByte(s[value.End:], '\n')
		end := len(s)
		if last >= 0 {
			end = value.End + last
		}
		if strings.Count(s[row:end], "|") >= 2 {
			return row, end
		}
	}
	const boundaries = "。！？；;，,\n"
	a := strings.LastIndexAny(s[:value.Start], boundaries)
	start := 0
	if a >= 0 {
		_, size := utf8.DecodeRuneInString(s[a:])
		start = a + size
	}
	end := len(s)
	if b := strings.IndexAny(s[value.End:], boundaries); b >= 0 {
		end = value.End + b
	}
	return start, end
}

// LocalText recovers context from the authorized source, not a clipped model quote.
func (s *Store) LocalText(id string) (Fact, string, bool) {
	f, ok := s.Get(id)
	if !ok || f.State != Confirmed || f.Location.Value.End == 0 {
		return Fact{}, "", false
	}
	ref, ok := s.Source(f.Source)
	if !ok {
		return Fact{}, "", false
	}
	start, end := clauseRange(ref.Excerpt, f.Location.Value)
	return f, ref.Excerpt[start:end], true
}

// Quotes uses only registered source bytes. Non-adjacent fragments stay
// separate, even when the model supplied both in one binding.
func (f Fact) Quotes(ref *chat.Citation) []string {
	if f.State != Confirmed || ref == nil || ref.ID != f.Source {
		return nil
	}
	if f.Excerpt != "" && strings.Contains(ref.Excerpt, f.Excerpt) {
		return []string{f.Excerpt}
	}
	a, b := f.Location.SubjectQuote, f.Location.Quote
	s := ref.Excerpt
	if a.Start < 0 || b.Start < 0 || a.End <= a.Start || b.End <= b.Start || a.End > len(s) || b.End > len(s) ||
		s[a.Start:a.End] != f.SubjectEvidence || s[b.Start:b.End] != f.ValueEvidence {
		return nil
	}
	if a.Start > b.Start {
		a, b = b, a
	}
	if a.End >= b.Start || strings.Trim(s[a.End:b.Start], " ，,\t") == "" {
		return []string{s[a.Start:max(a.End, b.End)]}
	}
	return []string{s[a.Start:a.End], s[b.Start:b.End]}
}

// ContextQuote expands a verified fragment within the same source. Keep a
// whole table row or sentence. Never join bytes from different passages.
func ContextQuote(source, quote string) string {
	if quote == "" {
		return ""
	}
	i := strings.Index(source, quote)
	if i < 0 {
		return ""
	}
	if i != strings.LastIndex(source, quote) {
		return source
	}
	const stops = "。！？；;!?\n"
	left, right := 0, len(source)
	if k := strings.LastIndexAny(source[:i], stops); k >= 0 {
		_, w := utf8.DecodeRuneInString(source[k:])
		left = k + w
	}
	end := i + len(quote)
	if z, _ := utf8.DecodeLastRuneInString(quote); strings.ContainsRune(stops, z) {
		right = end
	} else if k := strings.IndexAny(source[end:], stops); k >= 0 {
		_, w := utf8.DecodeRuneInString(source[end+k:])
		right = end + k + w
	}
	return strings.TrimSpace(source[left:right])
}

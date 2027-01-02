package response

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/domain/chat"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ExplanationStatus applies the access and adapter checks that remain after
// structural verification. Neutral prose still needs the existing review.
func ExplanationStatus(route tool.Routing, line string, refs *citation.Registry, pages []string) (verifiedHistory, unsupported bool) {
	if claimed, ok := HistoryClaim(line, pages); claimed {
		return ok, !ok
	}
	if !route.Unbacked("", line) {
		return false, false
	}
	sources := refs.Sources(line)
	if len(sources) == 0 {
		return false, true
	}
	for _, src := range sources {
		if !route.Unbacked(src.Excerpt, line) && SourceStatement(line, src.ID, src.Excerpt) {
			return false, false
		}
	}
	return false, true
}

type CheckedClaims struct {
	// NoContribution means this output consists only of server replacements
	// or layout. It does not change provider usage or the citation set.
	NoContribution bool
	Text           string
	Originals      []string
	Rejected       bool
	// Verified requires a complete, sourced statement. Neutral text is not evidence.
	Verified bool
}

// A link, a literal marker and an unrelated label do not authorize
// surrounding prose. Keep protected spans intact if the prose is rejected.
func checkUncited(line string, refs *citation.Registry, route tool.Routing) CheckedClaims {
	if route.Document != tool.Required || strings.IndexFunc(line, unicode.IsDigit) < 0 && !strings.Contains(line, "&") {
		return CheckedClaims{Text: line}
	}
	body, protected, precedingNumber := numericProse(line)
	body = contentBody(body)
	// A standalone HTTP link is a single GFM autolink. Never exempt a
	// neighboring statement, even when it appears on the same line.
	if (strings.HasPrefix(body, "https://") || strings.HasPrefix(body, "http://")) && strings.IndexFunc(body, unicode.IsSpace) < 0 && !strings.ContainsAny(body, "<>|") {
		if u, err := url.ParseRequestURI(body); err == nil && u.Hostname() != "" {
			return CheckedClaims{Text: line}
		}
	}
	if precedingNumber || requiresNumericEvidence(body) {
		if route.Format.Original || route.Format.Literal {
			if c := sourceSpans(line, refs); c.Text != "" {
				return c
			}
		}
		return CheckedClaims{Rejected: true, Text: protected}
	}
	return CheckedClaims{Text: line}
}

// Both cited and uncited claims inspect only the surrounding prose.
// Protected bytes can be retained, but never serve as a matching excerpt.
func numericProse(line string) (string, string, bool) {
	var plain, protected strings.Builder
	var precedingNumber bool
	// A protected field can separate assignments, even though none of
	// its internal punctuation, digits or labels are evidence.
	start := 0
	scanInline(line, func(span rawRange, k citation.SpanKind) {
		token := span.text(line)
		if k != citation.Link && k != citation.Literal {
			plain.WriteString(visibleProse(token))
			return
		}
		if protected.Len() > 0 {
			protected.WriteByte(' ')
		}
		protected.WriteString(token)
		if !precedingNumber && followsAssignmentSeparator(plain.String()[start:], line[span.end:]) {
			precedingNumber = true
		}
		plain.WriteByte(' ')
		start = plain.Len()
	})
	return plain.String(), protected.String(), precedingNumber
}

// CheckClaims only binds complete, normalized labels in prose. A leading
// reference applies to the statement on its right. A trailing reference
// cannot authorize the next value. Keep the exact bytes of accepted text.
func CheckClaims(line string, refs *citation.Registry, route tool.Routing, facts []evidence.Fact) CheckedClaims {
	// layoutState sends a soft pair as one unit. Check the visible
	// sentence, but keep the original containers and line break on success.
	if route.Document == tool.Required {
		if a, b, ok := strings.Cut(line, "\n"); ok && !strings.Contains(b, "\n") && softContinuation(a, b) && trailingScalar.MatchString(visibleBody(a)) {
			left, right := containers(a).text, containers(b).text
			view := left + " " + right
			c := CheckClaims(view, refs, route, facts)
			if !c.Rejected && c.Text == view {
				c.Text = line
			} else if c.Rejected && c.Text != "" && strings.HasPrefix(left, c.Text) && len(refs.Sources(c.Text)) > 0 {
				// Restore the container of a surviving first statement only.
				c.Text = a[:len(strings.TrimRightFunc(a, unicode.IsSpace))-len(left)] + c.Text
			}
			return c
		}
	}
	if !strings.Contains(line, "[D") {
		return checkUncited(line, refs, route)
	}
	if strings.ContainsAny(line, "*_") {
		if inner, ok := wrappedStatement(contentBody(line)); ok {
			c := checkStatements(inner, refs, route, facts)
			if !c.Rejected && c.Text == inner {
				c.Text = line
			}
			return c
		}
	}
	return checkStatements(line, refs, route, facts)
}

func checkStatements(line string, refs *citation.Registry, route tool.Routing, facts []evidence.Fact) CheckedClaims {
	result := CheckedClaims{Text: line}
	var active rawRange
	var keep strings.Builder
	var id, marker string
	start := 0
	unbound := false
	check := func(end int) {
		if end <= start {
			return
		}
		offset := start
		piece := line[start:end]
		body, gap := statementBody(piece, start > 0)
		start = end
		if id != "" {
			body = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(body, marker), marker))
		}
		var ref *chat.Citation
		if id != "" {
			ref = refs.Resolve(id)
		}
		idWasUnknown := id != "" && ref == nil
		valid, proven, quote := checkClaim(body, ref, route, facts)
		if strings.Trim(body, " 。,，;；\t") != "" {
			if proven {
				result.Verified = true
			} else {
				unbound = true
			}
		}
		id = ""
		if idWasUnknown && valid {
			// Remove just the scanner-owned token and its paired markup.
			// Literal examples and unrelated Markdown are not part of this range.
			if body == "" {
				result.Rejected = true
				return
			}
			if active.start >= offset && active.end <= end {
				piece = line[offset:active.start] + line[active.end:end]
			} else {
				valid = false
			}
		}
		if valid {
			if gap > 0 && keep.Len() == 0 {
				piece = piece[gap:]
			}
			keep.WriteString(piece)
			return
		}
		result.Rejected = true
		if quote != "" {
			result.Originals = append(result.Originals, quote)
		}
	}

	// Decide an exact compound at its own edge. A later sentence must
	// neither extend that source's scope nor invalidate a committed prefix.
	acceptCompound := func(end int) bool {
		if route.Document != tool.Required || end <= start {
			return false
		}
		piece := line[start:end]
		if !multipleAssignments(piece) {
			return false
		}
		body, gap := statementBody(piece, start > 0)
		if !completeCompound(body, refs, route, facts) {
			return false
		}
		if keep.Len() == 0 {
			piece = piece[gap:]
		}
		keep.WriteString(piece)
		start = end
		result.Verified = true
		id = ""
		return true
	}
	seen := false
	var boundary rawRange
	scanInline(line, func(span rawRange, k citation.SpanKind) {
		s, pos, end := span.text(line), span.start, span.end
		if k == citation.Label && refs.IsDocumentLabel(s, k) {
			label := labelEnvelope(line, pos, end)
			if label.start < start {
				label = rawRange{pos, end}
			}
			if id == "" && acceptCompound(label.end) {
				seen = true
				boundary = rawRange{}
				return
			}
			if id != "" {
				check(start + beforeLabel(line[start:label.start]))
			}
			// Do not let a trailing label validate an earlier independent
			// number. Keep punctuation next to a trailing label intact.
			if boundary.start > start && boundary.end <= label.start && strings.TrimSpace(line[boundary.end:label.start]) != "" && requiresNumericEvidence(visibleProse(line[start:boundary.start])) {
				check(boundary.start)
			}
			seen = true
			id = strings.Trim(s, "[]")
			active = label
			marker = label.text(line)
			// Include the marker so that trimming cannot turn a list prefix
			// into a bare dash or an incomplete ordered item.
			prefix, _ := statementBody(line[start:label.end], start > 0)
			if prefix != marker {
				check(label.end)
			}
		} else if k == citation.Prose {
			if id != "" {
				limit := len(s)
				if i := sentenceBoundary(s, false).start; i >= 0 {
					limit = i
				}
				if (limit < len(s) || end == len(line)) && acceptCompound(pos+limit) {
					return
				}
				if route.Document == tool.Required {
					assignmentBreaks(s, func(cut, next int) bool {
						check(pos + cut)
						return true
					})
				}
				if limit < len(s) && id != "" {
					check(pos + limit)
				}
			} else if route.Document == tool.Required {
				if stop := sentenceBoundary(s, true); stop.start >= 0 {
					boundary = rawRange{pos + stop.start, pos + stop.end}
				}
				assignmentBreaks(s, func(cut, next int) bool {
					if pos+next > boundary.end {
						boundary = rawRange{pos + cut, pos + next}
					}
					return false
				})
			}
		}
		return
	})
	if !seen {
		return checkUncited(line, refs, route)
	}
	check(len(line))
	result.Verified = result.Verified && !unbound && !result.Rejected
	result.Text = keep.String()
	if result.Rejected {
		result.Text = strings.Trim(result.Text, " ，,；;。\t")
	}
	return result
}

// A real citation identifies the source, not the truth of every phrase.
// Return the decision and its proof together so callers never infer proof
// from acceptance, the presence of digits, or another statement.
func checkClaim(body string, ref *chat.Citation, route tool.Routing, facts []evidence.Fact) (valid, proven bool, original string) {
	opaque := strings.ContainsAny(body, "[`")
	if !opaque {
		body = visibleProse(body)
	}
	if ref != nil && supportsBody(body, ref.Excerpt) && !route.Unbacked(ref.Excerpt, body) {
		return true, true, ""
	}
	plain, preceding := body, false
	if opaque {
		plain, _, preceding = numericProse(body)
	}
	// A trailing explanation does not change the scope of a scalar.
	// A verified part never certifies its free-text neighbours.
	if !preceding && !route.Unbacked("", body) {
		if strings.ContainsAny(plain, "，,。！？；;!?") && strings.ContainsAny(plain, "0123456789") {
			var checked, failed bool
			for part := range clauses(plain) {
				part = strings.TrimSpace(part)
				if !numericEvidence(part, true) {
					continue
				}
				checked = true
				if ref == nil || !supportsBody(part, ref.Excerpt) && !boundValues(part, ref, route.Text, facts) {
					failed = true
					break
				}
			}
			if !failed && checked {
				return true, false, ""
			}
			preceding = failed
		}
		if !preceding && !numericEvidence(plain, true) {
			return true, false, ""
		}
	}
	if ref == nil {
		return false, false, ""
	}
	if boundValues(body, ref, route.Text, facts) {
		return true, true, ""
	}
	quote := evidence.ContextQuote(ref.Excerpt, body)
	if quote == "" {
		if compact := strings.Join(strings.Fields(body), ""); compact != "" && strings.Contains(strings.Join(strings.Fields(ref.Excerpt), ""), compact) {
			quote = ref.Excerpt
		}
	}
	if quote != "" {
		return false, false, "资料原文：" + LiteralLabels(quote) + " [" + ref.ID + "]"
	}
	return false, false, ""
}

// A compact value may omit its label only if the current source and
// request identify a single binding. Never pick the first equal number.
func boundValues(body string, ref *chat.Citation, question string, facts []evidence.Fact) bool {
	if len(facts) == 0 {
		return false
	}
	question = tool.DirectiveText(question)
	field, value := assignment(body)
	if field != "" {
		if boundValue(field, value, ref, question, facts) {
			return true
		}
		if !multipleAssignments(body) {
			return false
		}
		// Only a connector following an assignment may end its value.
		// Never reinterpret an unmatched field as a bare value.
		for {
			i := strings.IndexAny(value, "和、")
			if i < 0 {
				return boundValue(field, value, ref, question, facts)
			}
			if !boundValue(field, strings.TrimSpace(value[:i]), ref, question, facts) {
				return false
			}
			_, width := utf8.DecodeRuneInString(value[i:])
			field, value = assignment(value[i+width:])
			if field == "" {
				return false
			}
		}
	}
	parts := strings.FieldsFunc(body, func(ch rune) bool { return ch == '和' || ch == '、' })
	for _, part := range parts {
		if !boundValue("", evidence.SourceDecimal(strings.TrimSpace(part)), ref, question, facts) {
			return false
		}
	}
	return len(parts) > 0
}

func boundValue(field, value string, ref *chat.Citation, question string, facts []evidence.Fact) bool {
	var match *evidence.Fact
	for i := range facts {
		f := &facts[i]
		if f.Source != ref.ID || f.Kind != "number" || value != f.Value+f.Unit || !f.SupportsUse(question) {
			continue
		}
		if field != "" && field != strings.TrimSpace(f.Subject+" "+f.Field) {
			continue
		}
		if len(f.Quotes(ref)) == 0 {
			continue
		}
		if match != nil && match.Binding != f.Binding {
			return false
		}
		match = f
	}
	return match != nil
}

// Separate a verified sentence before reviewing a following free assertion.
func SplitQuotedPrefix(line string, refs *citation.Registry) (string, string, bool) {
	if strings.Contains(line, "[D") {
		if i := strings.Index(line, "]。"); i >= 0 {
			end := i + len("]。")
			if end < len(line) && ExactQuote(line[:end], refs) {
				return line[:end], line[end:], true
			}
		}
	}
	return "", "", false
}

// Text restored after citation normalization can itself contain labels.
// Keep the characters visible as data, without registering another source.
func LiteralLabels(quote string) string {
	if !citation.ContainsMarker(quote) {
		return quote
	}
	var scan citation.Scanner
	var out strings.Builder
	_ = scan.Scan(quote, true, func(s string, k citation.SpanKind) error {
		if k == citation.Label {
			out.WriteString("`" + s + "`")
		} else {
			out.WriteString(s)
		}
		return nil
	})
	return out.String()
}

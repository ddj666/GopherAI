package response

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/tool"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// BareValue cannot establish a source or the subject of a measurement.
func BareValue(s string) bool { return detached.MatchString(strings.Trim(strings.TrimSpace(s), "*_ ")) }

var detached = regexp.MustCompile(`^[+−-]?[0-9]+(?:[.,][0-9]+)*\s*[a-zA-Z°℃℉%％]*[。.]?$`)

// ExactQuote verifies a complete excerpt. A coincident number or a self-reported
// source tag cannot by itself justify bypassing a measurement check.
func ExactQuote(line string, refs *citation.Registry) bool {
	line = strings.TrimPrefix(contentBody(line), "资料原文：")
	for _, r := range refs.Sources(line) {
		body, ok := strings.CutSuffix(strings.TrimRight(line, " 。"), "["+r.ID+"]")
		if !ok {
			continue
		}
		body = strings.TrimSpace(body)
		if body == "" || detached.MatchString(body) {
			continue
		}
		if CompleteStatement(r.Excerpt, body) {
			return true
		}
	}
	return false
}

func Supplement(raw string, pages []string, refs *citation.Registry, views []tool.Presentation) (string, bool) {
	body, kind := supplement(raw, pages, refs, views, nil)
	return body, kind != rejectedCell
}

// Carry the verdict with the cell. A second source scan cannot add
// evidence and would confuse server restorations with model text.
type cellOrigin uint8

const (
	rejectedCell cellOrigin = iota
	freeCell
	quotedCell
	restoredCell
)

func supplement(raw string, pages []string, refs *citation.Registry, views []tool.Presentation, validate func(string) CheckedClaims) (string, cellOrigin) {
	line := strings.TrimSpace(raw)
	if line == "" || line == "无" {
		return "", rejectedCell
	}
	body, marked := strings.CutPrefix(line, "补充：")
	if !marked {
		body, marked = strings.CutPrefix(line, "补充:")
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return "", rejectedCell
	}
	plain := listBody(body)
	// The scoped verdict includes the caller's facts and source policy.
	// A second, neutral verdict cannot relax or replace it.
	if claimed, ok := HistoryClaim(plain, pages); claimed {
		if ok {
			return body, quotedCell
		}
		return "", rejectedCell
	} else if validate != nil || refs.HasDocuments() {
		var checked CheckedClaims
		if validate != nil {
			checked = validate(plain)
		} else {
			checked = CheckClaims(plain, refs, tool.Routing{}, nil)
		}
		if checked.Rejected || validate != nil && checked.Text != plain {
			if checked.Text != "" && validate != nil {
				body = strings.TrimSuffix(body, plain) + checked.Text
				plain = checked.Text
			} else if len(checked.Originals) == 1 && !BareValue(strings.TrimSpace(strings.SplitN(plain, "[D", 2)[0])) {
				return strings.TrimSuffix(body, plain) + checked.Originals[0], restoredCell
			} else if validate != nil {
				return "", rejectedCell
			}
			// The standalone adapter uses neutral checks only for restoring
			// quotes. Its own views decide whether to accept other prose.
		}
		if ExactQuote(plain, refs) {
			return body, quotedCell
		}
	}
	// A history-only quotation must be attributable to a returned page.
	if !marked && len(pages) > 0 && len(refs.Sources(body)) == 0 && !strings.HasPrefix(body, "#") && !strings.HasPrefix(body, "- ") && !strings.HasPrefix(body, "|") {
		found := false
		for _, p := range pages {
			if strings.Contains(p, body) {
				found = true
				break
			}
		}
		if !found {
			return "", rejectedCell
		}
	}
	for _, v := range views {
		if v.RejectClaim != nil && v.RejectClaim(plain) {
			return "", rejectedCell
		}
	}
	return body, freeCell
}

// Keep free text and Markdown structure. Exact results may be placed as a
// paragraph, a list item, or a table cell. Resolve source cells separately.
func MixedCandidate(raw string, pages []string, refs *citation.Registry, views []tool.Presentation, trusted []string, used map[int]bool, validate func(string) CheckedClaims, scope ...tool.Routing) (string, bool, bool) {
	line := strings.TrimSpace(raw)
	cells := TableCells(line)
	table := cells != nil
	if !table {
		cells = []string{line}
	}
	pending := map[int]bool{}
	var first [2]string
	untrusted := first[:0]
	changed, retained := false, false
	for index, cell := range cells {
		cell = strings.TrimSpace(cell)
		if cell == "" {
			continue
		}
		value := listBody(cell)
		exact := false
		for i, l := range trusted {
			if value != l {
				continue
			}
			if used[i] || pending[i] {
				return "", false, false
			}
			pending[i] = true
			exact = true
			break
		}
		if exact {
			continue
		}
		// Verify the same unit as the document-only path, after matching
		// real tool rows. A bad suffix must not remove its verified neighbor.
		if table && len(scope) > 0 && scope[0].Document == tool.Required && orphanCell(cell) {
			cells[index] = " — "
			changed = true
			continue
		}
		original := cell
		body, kind := supplement(cell, pages, refs, views, validate)
		if kind == rejectedCell {
			if !table {
				return "", false, false
			}
			// Preserve column position and independently verified cells. Never place
			// a different tool's value into the rejected slot.
			cells[index] = " — "
			changed = true
			continue
		}
		if kind != restoredCell && (!table || strings.Trim(body, " \t-:—") != "") {
			retained = true
		}
		if kind == freeCell && len(cells) > 1 {
			untrusted = append(untrusted, listBody(body))
		}
		if table && body != original {
			cells[index] = " " + body + " "
			changed = true
		}
		if !table {
			line = body
		}
	}
	// A target and a claimed reading can occupy different columns.
	// Never attribute a trusted cell or a source quotation to its neighbor.
	if len(untrusted) > 1 {
		row := strings.Join(untrusted, " ")
		for _, v := range views {
			if v.RejectClaim != nil && v.RejectClaim(row) {
				return "", false, false
			}
		}
	}
	if changed {
		line = "|" + strings.Join(cells, "|") + "|"
	}
	for i := range pending {
		used[i] = true
	}
	return line, line != "", retained
}

// SourceStatement permits a copied field with an equivalent separator.
// A shared unit and scalar alone cannot establish what was measured.
func SourceStatement(line, id, excerpt string) bool {
	body, ok := strings.CutSuffix(strings.TrimRight(contentBody(line), " 。"), "["+id+"]")
	return ok && supportsBody(visibleProse(strings.TrimSpace(body)), excerpt)
}

// Keep the field and value intact. Only a separator at a scalar boundary
// may vary. A question mentioning a longer field cannot authorize a suffix.
func assignment(s string) (field, value string) {
	field, value = evidence.Assignment(s)
	if field == "" {
		return "", ""
	}
	value = evidence.SourceDecimal(value)
	// Only fold whitespace at the transition from a number to its unit.
	if j := strings.IndexFunc(value, unicode.IsSpace); j > 0 {
		unit := strings.TrimSpace(value[j:])
		first, _ := utf8.DecodeRuneInString(unit)
		if (unicode.IsLetter(first) || strings.ContainsRune("%％‰°℃℉", first)) && evidence.Scalar(value[:j]) {
			value = value[:j] + unit
		}
	}
	if prefix, ok := strings.CutSuffix(value, "％"); ok {
		value = prefix + "%"
	}
	return field, value
}

func supportsBody(body, excerpt string) bool {
	if body == "" || detached.MatchString(body) {
		return false
	}
	if CompleteStatement(excerpt, body) {
		return true
	}
	if strings.ContainsAny(excerpt, "*_") {
		excerpt = emphasisView(excerpt)
		if CompleteStatement(excerpt, body) {
			return true
		}
	}
	field, value := assignment(strings.TrimRight(body, " 。"))
	if field == "" {
		return false
	}
	for row := range strings.FieldsFuncSeq(excerpt, func(ch rune) bool { return strings.ContainsRune("。！？；;!?\n", ch) }) {
		key, v := assignment(strings.TrimSpace(row))
		if key == field && v == value {
			return true
		}
	}
	return false
}

// ResultPrefix accepts only a stand-alone result or an existing list marker.
func ResultPrefix(line, result string) (string, bool) {
	if listBody(line) != result {
		return "", false
	}
	return strings.TrimSuffix(line, result), true
}

// CompleteStatement checks the boundaries of the authorized text, never its
// meaning. Colons and commas can join a qualification to its value.
func CompleteStatement(source, claim string) bool {
	return statement(source, claim, "。！？；;!?\n")
}
func statement(source, claim, stops string) bool {
	claim = strings.TrimSpace(claim)
	if claim == "" {
		return false
	}
	for len(source) >= len(claim) {
		before, after, ok := strings.Cut(source, claim)
		if !ok {
			return false
		}
		left, right := strings.TrimRight(before, " \t\r"), strings.TrimLeft(after, " \t\r")
		a, _ := utf8.DecodeLastRuneInString(left)
		b, _ := utf8.DecodeRuneInString(right)
		z, _ := utf8.DecodeLastRuneInString(claim)
		if (left == "" || strings.ContainsRune(stops, a)) &&
			(right == "" || strings.ContainsRune(stops, b) || strings.ContainsRune(stops, z)) {
			return true
		}
		k := strings.IndexAny(after, stops)
		if k < 0 {
			break
		}
		_, w := utf8.DecodeRuneInString(after[k:])
		source = after[k+w:]
	}
	return false
}

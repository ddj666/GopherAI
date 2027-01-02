package response

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/tool"
	"encoding/json"

	"strings"
)

// CheckSourceLine preserves structural boundaries. A citation in a neighboring
// cell or JSON property cannot supply evidence for this value.
func CheckSourceLine(line string, refs *citation.Registry, route tool.Routing, facts []evidence.Fact) CheckedClaims {
	return checkSourceLine(line, refs, route, func(text string) CheckedClaims { return CheckClaims(text, refs, route, facts) })
}

// The caller owns any per-unit memo. Structural checks never move a verdict
// between different bytes, permissions, or executions.
func checkSourceLine(line string, refs *citation.Registry, route tool.Routing, check func(string) CheckedClaims) CheckedClaims {
	if JSONStart(line) {
		if json.Valid([]byte(line)) {
			return checkJSON(line, refs, route, check)
		}
		if route.Document == tool.Required || strings.Contains(line, `\u`) {
			return CheckedClaims{Rejected: true}
		}
	}
	cells := TableCells(strings.TrimSpace(line))
	if cells == nil {
		return check(line)
	}
	if route.Document == tool.Required && (route.Format.Original || route.Format.Literal) && refs.HasExactExcerpt(line) {
		return CheckedClaims{Text: line}
	}
	changed, retained := false, false
	// Identical adjacent cells use exactly the same scoped check. Never
	// carry a citation, a verdict on different bytes or a previous row.
	var previous string
	for i, cell := range cells {
		if i > 0 && previous == cell {
			cells[i] = cells[i-1]
			continue
		}
		previous = cell
		c := check(cell)
		if route.Document == tool.Required && orphanCell(cell) {
			c = CheckedClaims{Rejected: true}
		}
		if strings.Trim(c.Text, " \t-:—") != "" && !c.NoContribution {
			retained = true
		}
		if c.Rejected {
			if c.Text == "" {
				c.Text = "—"
			}
			c.Text = " " + c.Text + " "
		}
		if cell != c.Text {
			cells[i] = c.Text
			changed = true
		}
	}
	if changed {
		line = "|" + strings.Join(cells, "|") + "|"
	}
	return CheckedClaims{Text: line, NoContribution: !retained}
}

// Inspect decoded string tokens, including duplicate keys and escaped labels.
// Rewrite only changed strings. Do not reserialize unaffected user JSON or
// convert its numbers to floats.
func checkJSON(raw string, refs *citation.Registry, route tool.Routing, check func(string) CheckedClaims) CheckedClaims {
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	var out strings.Builder
	copied := 0
	var depth int
	var numeric, standalone, nested, extra, retained bool
	var isolated string
	var verified []string
	// Within one object, only the normalized claim and its verdict are
	// independent of position. Re-evaluate key role, nesting and spelling
	// for every token. No memo survives this call.
	var previous, source string
	var verdict CheckedClaims
	var standaloneLabel, previousMarker bool
	required := route.Document == tool.Required
	if required && refs.HasExactExcerpt(raw) {
		return CheckedClaims{Text: raw}
	}
	limit := len(strings.TrimRight(raw, " \r\n\t"))
	for int(d.InputOffset()) < limit {
		before := int(d.InputOffset())
		token, err := d.Token()
		if err != nil {
			return CheckedClaims{Rejected: true}
		}
		switch tok := token.(type) {
		case json.Delim:
			if tok == '{' || tok == '[' {
				depth++
				nested = nested || depth > 1 || tok == '['
			} else {
				depth--
			}
			continue
		case json.Number:
			if numeric {
				extra = true
			}
			numeric = true
			isolated = tok.String()
			continue
		}
		str, ok := token.(string)
		if !ok {
			retained = true
			extra = true
			continue
		}
		end := int(d.InputOffset())
		key := strings.HasPrefix(strings.TrimLeft(raw[end:], " \t\r\n"), ":")
		// Keys and values still retain their own roles. An identical
		// normalized value can reuse label discovery within this object.
		same := previous == str && str != ""
		marker := previousMarker
		if !same {
			marker = strings.Contains(str, "D") && citation.ContainsMarker(str)
		}
		if !marker {
			visible := visibleProse(str)
			if !key {
				extra = true
				if evidence.Scalar(visible) {
					numeric = true
					continue
				}
			}
			if !required || !requiresNumericEvidence(visible) && !(strings.ContainsAny(str, "[`") && multipleAssignments(str)) {
				if !key && strings.TrimSpace(str) != "" {
					retained = true
				}
				continue
			}
		}
		if !same {
			previous, previousMarker = str, marker
			source, _ = refs.ForValidation().Clean(str)
			verdict = check(source)
			standaloneLabel = marker && strings.TrimSpace(citation.WithoutDocumentMarkers(source)) == ""
		}
		c := verdict
		if marker {
			if standaloneLabel {
				standalone = true
			} else if required && !nested && !key && !c.Rejected && c.Verified {
				verified = append(verified, c.Text)
			} else if !key && !c.Rejected {
				extra = true
			}
		}
		if !key && strings.TrimSpace(c.Text) != "" && !c.NoContribution {
			retained = true
		}
		if c.Rejected && c.Text == "" {
			c.Text = "—"
		}
		start := before + strings.IndexByte(raw[before:end], '"')
		if c.Text == str && (!marker || !strings.Contains(raw[start:end], `\u`)) {
			continue
		}
		// Renaming a key could create a duplicate or change the schema.
		if key {
			return CheckedClaims{Rejected: true}
		}
		out.WriteString(raw[copied:start])
		value, _ := json.Marshal(c.Text)
		out.Write(value)
		copied = end
	}
	// No schema binds a scalar to another value's citation. For flat
	// records recover independently verified statements only. An isolated
	// numeric lexeme can be shown separately, never as a cited property.
	if numeric {
		if standalone && !refs.HasExactExcerpt(raw) {
			return CheckedClaims{Rejected: true}
		}
		if required {
			if nested || len(verified) == 0 {
				return CheckedClaims{Rejected: true}
			}
			text := strings.Join(verified, "\n")
			if isolated != "" && !extra {
				text += "\n\n独立数值（未经核验） `" + isolated + "`"
			}
			return CheckedClaims{Text: text}
		}
	}
	if copied == 0 {
		return CheckedClaims{Text: raw}
	}
	out.WriteString(raw[copied:])
	return CheckedClaims{Text: out.String(), NoContribution: !retained}
}

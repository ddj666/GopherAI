package response

import (
	"GopherAI/internal/agent/evidence"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Hold one numeric line and at most one potential GFM header.
// Downstream table checks (including mixed tools and review) share the same row.
type layoutState struct {
	held           string
	possibleHeader string
	columns        int
	table          bool
}

func edged(line string) string {
	s := strings.TrimSpace(line)
	if !strings.HasPrefix(s, "|") {
		s = "|" + s
	}
	if !strings.HasSuffix(s, "|") || strings.HasSuffix(s, `\|`) {
		s += "|"
	}
	return s
}
func separator(cells []string, n int) bool {
	if len(cells) != n {
		return false
	}
	for _, cell := range cells {
		cell = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(cell), ":"), ":")
		if cell == "" || strings.Trim(cell, "-") != "" {
			return false
		}
	}
	return true
}

var trailingScalar = regexp.MustCompile(`(?:^|[^a-zA-Z0-9_.])[-+−]?[0-9][0-9,.]*[0-9]$|(?:^|[^a-zA-Z0-9_.])[0-9]$`)

// The second line may repeat a block quote marker. Strip containers
// before testing the first visible rune, including decoded spaces.
func softContinuation(prev, next string) bool {
	a, b := containers(prev), containers(next)
	// A paragraph may omit one or more enclosing quote markers on its
	// continuation. An additional marker or a fresh block starts a new unit.
	_, heading := a.heading()
	if b.depth > a.depth || b.item || b.text == "" || JSONStart(b.text) || heading || strings.HasSuffix(prev, "  ") || strings.HasSuffix(prev, `\`) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(visibleProse(b.text)))
	return unicode.IsLetter(r) || strings.ContainsRune("%％‰°℃℉", r)
}

func (v *Verifier) independentStatement(line string) bool {
	if !strings.Contains(line, "[D") {
		return false
	}
	c := v.Claim(line)
	return c.Verified && !c.Rejected
}

func numericTail(plain string) bool {
	body := visibleBody(plain)
	if !trailingScalar.MatchString(body) {
		return false
	}
	// A complete measurement earlier on the line says nothing about
	// the last statement. Work in comparison coordinates only.
	if !evidence.HasQuantity(body) {
		return true
	}
	if cut := strings.LastIndexAny(body, "。！？；;!?"); cut >= 0 {
		_, n := utf8.DecodeRuneInString(body[cut:])
		body = body[cut+n:]
	}
	start := 0
	assignmentBreaks(body, func(_, next int) bool { start = next; return false })
	return !evidence.HasQuantity(body[start:])
}

func (l *layoutState) feed(v *Verifier, line string, newline bool) error {
	s := strings.TrimSpace(line)
	// A bare pipe in a continuation is ambiguous until the next line.
	// Only a matching GFM delimiter turns it into a table header.
	if l.possibleHeader != "" {
		header, prev := l.possibleHeader, l.held
		l.possibleHeader, l.held = "", ""
		if separator(TableCells(edged(s)), len(TableCells(edged(header)))) {
			l.table = true
			if err := v.consume(prev, true); err != nil {
				return err
			}
			if err := v.row(header, true); err != nil {
				return err
			}
			return v.row(line, newline)
		}
		if err := v.consume(prev+"\n"+header, true); err != nil {
			return err
		}
	}
	if l.held != "" {
		prev := l.held
		l.held = ""
		if l.columns > 0 && separator(TableCells(edged(s)), l.columns) {
			l.table = true
			if err := v.row(prev, true); err != nil {
				return err
			}
			return v.row(line, newline)
		}
		// A failed header candidate is ordinary prose again. Only a numeric
		// tail can absorb the next line, never a complete table row.
		numeric := l.columns == 0
		if !numeric && !l.table && !strings.HasSuffix(strings.TrimSpace(prev), "|") {
			md := v.md
			plain, literal := md.Inspect(prev)
			numeric = !literal && numericTail(plain)
		}
		if numeric && softContinuation(prev, line) && !v.independentStatement(line) {
			if len(prev)+len(line)+1 > MaxControlBytes {
				return errors.New("跨行内容超出限制")
			}
			if newline && strings.Contains(s, "|") {
				l.held, l.possibleHeader = prev, line
				return nil
			}
			return v.consume(prev+"\n"+line, newline)
		}
		if err := v.consume(prev, true); err != nil {
			return err
		}
	}
	if l.table && endsTable(s) {
		l.table = false
	}
	if l.table && strings.Contains(s, "|") {
		return v.row(line, newline)
	}
	if !newline || s == "" || len(line) > MaxControlBytes || JSONStart(s) {
		return v.consume(line, newline)
	}
	if !strings.Contains(s, "|") && !strings.ContainsAny(s, "0123456789&０１２３４５６７８９") {
		return v.consume(line, newline)
	}
	// A link, a code span and a leading source can all precede an
	// unfinished quantity. Inspect the visible tail even on marked lines.
	md := v.md
	plain, literal := md.Inspect(line)
	if !literal {
		if strings.Contains(plain, "|") {
			l.held, l.columns = line, len(TableCells(edged(s)))
			return nil
		}
		if _, heading := containers(s).heading(); !heading && !l.table && !strings.HasSuffix(line, "  ") && !strings.HasSuffix(line, `\`) {
			if numericTail(plain) {
				l.held, l.columns = line, 0
				return nil
			}
		}
	}
	return v.consume(line, newline)
}

// Mixed tools and deferred reviews work on canonical cells. A direct
// document answer can keep the exact Markdown if no cell was rewritten.
func (v *Verifier) row(line string, newline bool) error {
	canonical := edged(line)
	if !v.Mixed && v.KeepLayout && canonical != line {
		v.rawRow = line
	}
	err := v.consume(canonical, newline)
	v.rawRow = ""
	return err
}

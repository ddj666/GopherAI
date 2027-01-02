package response

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const historyName = "历史原文"
const historyLabel = historyName + "："

// Only the field prefix has a display view. The returned quotation must
// remain a continuous slice, including any markup inside the quotation.
func historyField(s string) (string, bool) {
	s = contentBody(s)
	for {
		// The supplement marker itself can be emphasized with the field.
		if len(s) > 0 && (s[0] == '*' || s[0] == '_') {
			inner := strings.TrimLeft(s, "*_")
			mark := s[:len(s)-len(inner)]
			if strings.HasPrefix(inner, "补充：") || strings.HasPrefix(inner, "补充:") {
				if content, ok := strings.CutSuffix(inner, mark); ok {
					s = containers(content).text
					continue
				}
				_, n := utf8.DecodeRuneInString(inner[len("补充"):])
				if content, ok := strings.CutPrefix(inner[len("补充")+n:], mark); ok {
					s = containers(content).text
					continue
				}
			}
		}
		if rest, ok := strings.CutPrefix(s, "补充："); ok {
			s = containers(rest).text
			continue
		}
		if rest, ok := strings.CutPrefix(s, "补充:"); ok {
			s = containers(rest).text
			continue
		}
		break
	}
	if quote, ok := strings.CutPrefix(s, historyLabel); ok {
		return quote, true
	}
	// Decode only the delimiter and prefix. In Markdown a single slash
	// escapes an ASCII colon, but a doubled slash displays a literal slash.
	for i := 0; i < len(s); {
		ch, size := edgeRune(s[i:])
		if ch != ':' && ch != '：' {
			i += size
			continue
		}
		prefix, rest := s[:i], s[i+size:]
		if ch == ':' && size == 1 && strings.HasSuffix(prefix, "\\") && !strings.HasSuffix(prefix, "\\\\") {
			prefix = prefix[:len(prefix)-1]
		}
		if strings.TrimSpace(visibleProse(prefix)) == historyName {
			return rest, true
		}
		// A paired wrapper may close just after the delimiter or surround
		// the entire field. Never discard an unverified trailing comment.
		mark := prefix[:len(prefix)-len(strings.TrimLeft(prefix, "*_"))]
		if mark != "" && strings.TrimSpace(visibleProse(prefix[len(mark):])) == historyName {
			if quote, ok := strings.CutPrefix(rest, mark); ok {
				return quote, true
			}
			if quote, ok := strings.CutSuffix(rest, mark); ok {
				return quote, true
			}
			return "", true
		}
		return "", false
	}
	return "", false
}

func HistoryClaim(cell string, pages []string) (claimed, verified bool) {
	if !strings.Contains(cell, "历") && !strings.Contains(cell, "&") {
		return false, false
	}
	quote, ok := historyField(cell)
	if !ok {
		return false, false
	}
	quote = strings.TrimSpace(quote)
	if quote != "" {
		for _, page := range pages {
			if strings.Contains(page, quote) {
				return true, true
			}
		}
	}
	return true, false
}

// A possible field starts at a line or cell boundary. While reading a
// prefix, even markup is reversible. Ordinary words leave this state
// immediately. Once the label matches, inspect the complete row once.
type historyGate struct {
	pages     []string
	held      strings.Builder
	md        MarkdownLine
	start     int
	replaced  bool
	prose     bool
	matched   int
	columns   int
	table     bool
	header    string
	lookahead strings.Builder
}

func historyPrefix(r rune) bool {
	return unicode.IsSpace(r) || r >= '0' && r <= '9' || strings.ContainsRune(">*_+-.、)补充:：[]xX&#", r)
}

func (g *historyGate) stage(p *Pipeline, line string) error {
	start := 0
	if g.prose {
		start = len(line)
	}
	if g.matched < len(historyName) {
		for i, r := range line {
			if r == '|' {
				g.prose = false
				g.matched = 0
				start = i + 1
				continue
			}
			if g.prose {
				continue
			}
			if r == '&' {
				// May be an encoded field character. Wait for the whole prefix.
				g.matched = len(historyName)
				break
			}
			if r == '*' || r == '_' || g.matched == 0 && historyPrefix(r) {
				continue
			}
			next, size := utf8.DecodeRuneInString(historyName[g.matched:])
			if next == r {
				g.matched += size
				if g.matched == len(historyName) {
					break
				}
				continue
			}
			g.prose = true
			g.matched = 0
			start = len(line)
		}
	}
	if start > 0 {
		if g.held.Len() > 0 {
			if err := p.emit(g.held.String()); err != nil {
				return err
			}
			g.held.Reset()
		}
		if err := p.emit(line[:start]); err != nil {
			return err
		}
	}
	if g.held.Len()+len(line)-start > MaxControlBytes {
		return errors.New("历史摘录超出限制")
	}
	g.held.WriteString(line[start:])
	return nil
}

// Only genuine cells can terminate a quote. Borderless GFM headers
// need one delimiter line of lookahead when the header itself is a claim.
func (g *historyGate) publish(p *Pipeline, raw string, table bool) error {
	from := p.text.Len() - g.start
	cells := []string{raw}
	if table {
		cells = TableCells("|" + raw + "|")
	}
	var out strings.Builder
	pos := 0
	for _, c := range cells {
		span := rawRange{pos, pos + len(c)}
		if pos >= from {
			if claimed, ok := HistoryClaim(span.text(raw), g.pages); claimed && !ok {
				out.WriteString(raw[from:pos])
				if table {
					out.WriteString("—")
				}
				from = span.end
				g.replaced = true
			}
		}
		pos = span.end + 1
	}
	if from == p.text.Len()-g.start {
		return p.emit(raw[from:])
	}
	out.WriteString(raw[from:])
	return p.emit(out.String())
}

func (g *historyGate) push(p *Pipeline, s string, finish bool) error {
	for {
		line, rest, nl := strings.Cut(s, "\n")
		if g.header != "" {
			if g.lookahead.Len()+len(line) > MaxControlBytes {
				return errors.New("表格分隔行超出限制")
			}
			g.lookahead.WriteString(line)
			if !nl && !finish {
				return nil
			}
			line = g.lookahead.String()
			g.lookahead.Reset()
			g.table = separator(TableCells(edged(line)), g.columns)
			g.columns = 0
			if err := g.publish(p, g.header, g.table); err != nil {
				return err
			}
			g.header = ""
			if err := p.emit("\n"); err != nil {
				return err
			}
			g.start = p.text.Len()
		}
		if err := g.stage(p, line); err != nil {
			return err
		}
		if !nl && !finish {
			return nil
		}
		tail := g.held.String()
		g.held.Reset()
		raw := p.text.String()[g.start:] + tail
		srow := strings.TrimSpace(raw)
		// A standalone heading can lose its entire contents during label
		// cleanup. Only drop that pending candidate, never a literal heading.
		if p.text.Len() == 0 && p.scanner.RemovedLabel() && len(srow) > 0 && len(srow) <= 6 && strings.Trim(srow, "#") == "" {
			tail = ""
		}
		matched := g.matched == len(historyName)
		g.prose, g.matched = false, 0
		if g.table && endsTable(srow) {
			g.table = false
		}

		literal := false
		if matched || strings.ContainsAny(raw, "`~") {
			_, literal = g.md.Inspect(raw)
		}
		bordered := strings.HasPrefix(srow, "|") && strings.HasSuffix(srow, "|") && !strings.HasSuffix(srow, `\|`)
		header := !literal && nl && strings.Contains(srow, "|")
		var cells []string
		if g.columns > 0 || header && !g.table {
			cells = TableCells(edged(srow))
		}
		g.table = g.table || g.columns > 0 && separator(cells, g.columns)
		g.columns = 0
		if header && !g.table {
			g.columns = len(cells)
			if matched && !bordered && g.columns > 1 {
				if len(raw) > MaxControlBytes {
					return errors.New("历史表头超出限制")
				}
				g.header = raw
				s = rest
				continue
			}
		}
		if matched && !literal {
			if err := g.publish(p, raw, g.table || bordered); err != nil {
				return err
			}
		} else if err := p.emit(tail); err != nil {
			return err
		}
		if !nl {
			return nil
		}
		if err := p.emit("\n"); err != nil {
			return err
		}
		g.start = p.text.Len()
		s = rest
	}
}

package citation

import (
	"GopherAI/internal/domain/chat"
	"encoding/json"
	"strings"
)

// Index only authorized, complete documents of the same bounded size as
// response.Control. Store slices of existing immutable strings, not copies.
func (d *Registry) indexJSON(ref chat.Citation) {
	raw := strings.TrimSpace(ref.Excerpt)
	if len(raw) < 2 || len(raw) > 64<<10 || (raw[0] != '{' && raw[0] != '[') || !json.Valid([]byte(raw)) {
		return
	}
	if d.excerpts == nil {
		d.excerpts = make(map[string][]string)
	}
	d.excerpts[raw] = append(d.excerpts[raw], ref.ID)
}

// A complete JSON value cannot be a proper prefix of another object or
// array. Check both ends so an interior property never authorizes its parent.
func (d *Registry) excerpt(s string, final bool) (int, []string, bool) {
	body := strings.TrimLeft(s, " \t\r")
	if len(body) == 0 {
		return 0, nil, !final && len(s) < 64<<10
	}
	if body[0] != '{' && body[0] != '[' {
		return 0, nil, false
	}
	for raw, ids := range d.excerpts {
		if len(body) < len(raw) {
			if !final && len(s) < 64<<10 && strings.HasPrefix(raw, body) {
				return 0, nil, true
			}
			continue
		}
		if !strings.HasPrefix(body, raw) {
			continue
		}
		rest := strings.TrimLeft(body[len(raw):], " \t\r")
		if rest == "" && !final {
			return 0, nil, len(s) < 64<<10
		}
		if rest == "" || rest[0] == '\n' {
			return len(s) - len(rest), ids, false
		}
	}
	return 0, nil, false
}

func (d *Registry) fragments(s string, visit func(string, []string)) {
	if len(d.excerpts) == 0 {
		visit(s, nil)
		return
	}
	// A fenced code example can contain both a complete excerpt and a
	// label. Keep the fence intact when splitting ordinary source text.
	var md Scanner
	for i := 0; i < len(s); {
		if n, ids, _ := d.excerpt(s[i:], true); n > 0 && md.width == 0 && md.link.depth == 0 {
			if i > 0 {
				visit(s[:i], nil)
			}
			visit(s[i:i+n], ids)
			s = s[i+n:]
			i = 0
		}
		j := strings.IndexByte(s[i:], '\n')
		if j < 0 {
			break
		}
		_ = md.Scan(s[i:i+j+1], false, func(string, SpanKind) error { return nil })
		i += j + 1
	}
	if s != "" {
		visit(s, nil)
	}
}
func (d *Registry) HasExactJSON(line string) bool {
	return len(d.excerpts) > 0 && len(d.excerpts[strings.TrimSpace(line)]) > 0
}

package response

import (
	"encoding/json"
	"regexp"
	"strings"
)

const MaxControlBytes = 64 << 10

var internalStep = regexp.MustCompile(`\btool-[0-9]+-[0-9]+\b`)
var partialLayout = regexp.MustCompile(`^\{\s*"(?:_gopherai|layout|steps)"\s*:`)

// LayoutControl classifies an entire object, not individual properties.
// A malformed private directive must not be echoed as a normal answer.
func LayoutControl(raw, plain string) bool {
	if !strings.HasPrefix(raw, "{") {
		return internalStep.MatchString(plain)
	}
	// Inspect keys in order. A later duplicate must never conceal an
	// escaped step ID or a reserved discriminator.
	if !json.Valid([]byte(raw)) {
		return partialLayout.MatchString(raw) || strings.Contains(raw, "_gopherai") || internalStep.MatchString(plain)
	}
	d := json.NewDecoder(strings.NewReader(raw))
	_, _ = d.Token()
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return true
		}
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return true
		}
		switch key {
		case "_gopherai":
			var kind string
			if json.Unmarshal(value, &kind) == nil && kind == "result_layout" {
				return true
			}
		case "steps":
			if internalStep.Match(value) {
				return true
			}
			var ids []string
			if json.Unmarshal(value, &ids) == nil {
				for _, id := range ids {
					if internalStep.MatchString(id) {
						return true
					}
				}
			}
		}
	}
	return false
}

// A control object occupies complete lines outside Markdown literals.
// Track nesting once per byte and keep at most one bounded candidate.
type Control struct {
	buf                   strings.Builder
	depth                 int
	quoted, escaped, drop bool
}

// JSONStart excludes citation markers and ordinary Markdown links.
func JSONStart(s string) bool {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "{") {
		return true
	}
	rest, array := strings.CutPrefix(s, "[")
	if !array {
		return false
	}
	rest = strings.TrimSpace(rest)
	if rest == "" || strings.ContainsAny(rest[:1], "{[\"") {
		return true
	}
	// A scalar can be the first element of an incomplete array. Distinguish
	// [1] title, [D1] and link labels before holding the next line.
	if !strings.ContainsAny(rest[:1], "-0123456789tfn") {
		return false
	}
	// A closed numeric list can be a Markdown label, e.g. [1,2](url).
	// Only classify that complete line as an array if it parses as one.
	if end := strings.IndexByte(rest, ']'); end >= 0 && !strings.ContainsAny(rest[:end], "{[\"") {
		return json.Valid([]byte(s))
	}
	first, _, _ := strings.Cut(rest, ",")
	first = strings.TrimSpace(first)

	if json.Valid([]byte(first)) {
		return true
	}
	return json.Valid([]byte(s))
}

func (c *Control) Active() bool { return c.depth > 0 }
func (c *Control) Push(line string) (text string, private, ready bool) {
	if !c.Active() && !JSONStart(line) {
		return line, false, true
	}
	if !c.drop {
		if c.buf.Len()+len(line)+1 > MaxControlBytes {
			// A late field may still identify a private control.
			c.drop = true
		}
		if c.buf.Len() > 0 {
			c.buf.WriteByte('\n')
		}
	}
	for i := 0; i < len(line); i++ {
		b := line[i]
		if c.escaped {
			c.escaped = false
			continue
		}
		if c.quoted && b == '\\' {
			c.escaped = true
			continue
		}
		if b == '"' {
			c.quoted = !c.quoted
			continue
		}
		if c.quoted {
			continue
		}
		if b == '{' || b == '[' {
			c.depth++
		}
		if b == '}' || b == ']' {
			c.depth--
			if c.depth <= 0 {
				break
			}
		}
	}
	if c.drop {
		c.buf.Reset()
		if !c.Active() {
			*c = Control{}
		}
		return
	}
	c.buf.WriteString(line)
	if c.Active() {
		return "", false, false
	}
	return c.Finish()
}
func (c *Control) Finish() (text string, private, ready bool) {
	text = c.buf.String()
	ready = text != "" && !c.drop
	*c = Control{}
	return text, ready && LayoutControl(strings.TrimSpace(text), text), ready
}

// encoding/json accepts duplicate keys and case variants by default.
// The private layout grammar allows two case-sensitive keys and an optional reserved discriminator.
func layoutRequest(raw string) (string, []string, bool) {
	if len(raw) > MaxControlBytes || !json.Valid([]byte(raw)) {
		return "", nil, false
	}
	d := json.NewDecoder(strings.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return "", nil, false
	}
	var layout string
	var steps []string
	var haveLayout, haveSteps, tagged bool
	for d.More() {
		name, err := d.Token()
		if err != nil {
			return "", nil, false
		}
		switch name {
		case "_gopherai":
			var kind string
			if tagged || d.Decode(&kind) != nil || kind != "result_layout" {
				return "", nil, false
			}
			tagged = true
		case "layout":
			if haveLayout || d.Decode(&layout) != nil {
				return "", nil, false
			}
			haveLayout = true
		case "steps":
			if haveSteps || d.Decode(&steps) != nil {
				return "", nil, false
			}
			haveSteps = true
		default:
			return "", nil, false
		}
	}
	return layout, steps, haveLayout && haveSteps && (layout == "list" || layout == "table")
}

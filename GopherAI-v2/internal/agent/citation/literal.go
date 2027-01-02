package citation

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Keep the same bounded left context for both whole answers and fragments.
const contextBytes = 72

func contextSuffix(s string) string {
	if len(s) > contextBytes {
		s = s[len(s)-contextBytes:]
		for len(s) > 0 && !utf8.RuneStart(s[0]) {
			s = s[1:]
		}
	}
	return s
}

var roundID = regexp.MustCompile(`（D[0-9]+）`)

// Preserve the normalized left context only. It is enough to decide before
// publishing a streaming token, without retaining or replaying the answer.
func literalContext(s string) string {
	s = contextSuffix(s)
	if i := strings.LastIndexAny(s, "\n\r。！？；;，,|"); i >= 0 {
		_, n := utf8.DecodeRuneInString(s[i:])
		s = s[i+n:]
	}
	return strings.TrimRight(strings.Map(func(r rune) rune {
		if strings.ContainsRune(" *_\t", r) {
			return -1
		}
		return r
	}, s), "：:")
}

func (d *Registry) indexLiterals(text string) {
	for _, loc := range roundID.FindAllStringIndex(text, -1) {
		label := text[loc[0]:loc[1]]
		key := literalContext(text[:loc[0]])
		if key == "" {
			continue
		}
		if d.literals == nil {
			d.literals = make(map[string]map[string]bool)
		}
		if d.literals[label] == nil {
			d.literals[label] = map[string]bool{}
		}
		d.literals[label][key] = true
	}
}

func (p *Scanner) protectRound(prefix, label string) bool {
	left := strings.TrimRight(contextSuffix(prefix), " \t*_")
	last, _ := utf8.DecodeLastRuneInString(left)
	if strings.ContainsRune("('\"“‘「", last) {
		return true
	}
	if p.registry == nil {
		return false
	}
	if keys := p.registry.literals[label]; len(keys) > 0 {
		key := literalContext(prefix)
		for i := range key {
			if keys[key[i:]] {
				return true
			}
		}
	}
	// Only old references without excerpts require the previous classifier.
	if ref := p.registry.Resolve(strings.TrimSuffix(strings.TrimPrefix(label, "（"), "）")); ref != nil && ref.Excerpt == "" {
		return legacyLiteralField(prefix)
	}
	return false
}

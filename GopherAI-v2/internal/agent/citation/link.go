package citation

const (
	maxLinkBytes = 4096
	maxLinkDepth = 32
)

// Stream the URL verbatim. No part of a destination needs buffering.
// A blank line always ends an unfinished inline link.
type linkState struct {
	depth, size                       int
	quote                             byte
	escape, started, gap, newline, cr bool
}

// consume returns false when the same byte needs to be reconsidered as
// ordinary prose, including the first '[' after an incomplete URL.
func (s *linkState) consume(b byte) bool {
	if s.cr && b == '\n' {
		s.cr = false
		return true
	}
	s.cr = b == '\r'
	if s.size <= maxLinkBytes {
		s.size++
	}
	if b == '\n' || b == '\r' {
		if s.newline || s.size > maxLinkBytes || s.depth > maxLinkDepth {
			*s = linkState{}
			return true
		}
		s.newline = true
		s.gap = s.started
		s.escape = false
		return true
	}
	if s.escape {
		s.escape = false
		s.newline = false
		return true
	}
	if b == ' ' || b == '\t' {
		s.gap = s.started
		return true
	}
	s.newline = false
	if s.quote != 0 {
		if b == '\\' {
			s.escape = true
		} else if b == s.quote {
			s.quote = 0
		}
		s.gap = false
		return true
	}
	if !s.started && b == '<' {
		s.quote = '>'
	}
	if s.gap {
		// After the destination only a title or the closing delimiter can
		// follow. Resume at a word boundary on malformed or oversized links.
		switch {
		case b == ')':
		case b == '"' || b == '\'':
			s.quote = b
		case b == '(':
			s.quote = ')'
		default:
			*s = linkState{}
			return false
		}
	}
	s.started = true
	s.gap = false
	if s.quote != 0 {
		return true
	}
	switch b {
	case '\\':
		s.escape = true
	case '(':
		s.depth++
	case ')':
		s.depth--
		if s.depth == 0 {
			*s = linkState{}
		}
	}
	return true
}

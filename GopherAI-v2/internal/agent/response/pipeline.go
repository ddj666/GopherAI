// Package response delivers the exact byte sequence used for persistence.
// Ordinary answers, streamed chunks and adapter results share one scanner.
package response

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/domain/chat"
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

type Pipeline struct {
	ctx       context.Context
	refs      *citation.Registry
	scanner   *citation.Stream
	pending   string
	text      answerText
	send      func(string) error
	candidate bool
	visible   bool
	history   *historyGate
}

// A single accepted fragment already owns an immutable string. Build
// a separate buffer only when a later fragment actually needs appending.
type answerText struct {
	first  string
	joined strings.Builder
}

func (b *answerText) Len() int { return len(b.first) + b.joined.Len() }
func (b *answerText) String() string {
	if b.first != "" {
		return b.first
	}
	return b.joined.String()
}
func (b *answerText) append(s string) {
	if b.first != "" {
		b.joined.Grow(len(b.first) + len(s))
		b.joined.WriteString(b.first)
		b.first = ""
	} else if b.joined.Len() == 0 {
		b.first = s
		return
	}
	b.joined.WriteString(s)
}

func New(ctx context.Context, refs *citation.Registry, send func(string) error) *Pipeline {
	p := &Pipeline{ctx: ctx, refs: refs, send: send}
	p.scanner = refs.Stream(p.accept)
	return p
}

// Most replies contain no history marker. Allocate the Markdown lookahead
// only when there are pages or a possible label actually arrives.
func (p *Pipeline) CheckHistory(pages []string) {
	p.candidate = true
	if len(pages) > 0 {
		p.history = &historyGate{pages: pages}
	}
}

// Once a non-field line starts, a label can only start in a new cell
// or on a new line. Do not rescan prose chunks for a label in the middle.
func (p *Pipeline) watchHistory(s string) bool {
	if p.history != nil {
		return true
	}
	if s == "" {
		return false
	}
	// A leading ASCII word cannot start a field or a Markdown container.
	if p.text.Len() == 0 && !(s[0] >= 'a' && s[0] <= 'z' || s[0] >= 'A' && s[0] <= 'Z') {
		first, _ := utf8.DecodeRuneInString(s)
		if first == '历' || historyPrefix(first) {
			return true
		}
	}
	return strings.IndexByte(s, '|') >= 0 || strings.IndexByte(s, '\n') >= 0
}

func (p *Pipeline) accept(s string) error {
	if p.candidate && p.watchHistory(s) {
		// The citation scanner emits an authorized JSON excerpt as one span.
		if p.refs.HasExactJSON(s) && (p.history == nil || p.history.header == "" && p.history.held.Len() == 0) {
			if err := p.emit(s); err != nil {
				return err
			}
			if p.history != nil {
				p.history.start = p.text.Len()
			}
			return nil
		}
		if p.history == nil {
			p.history = &historyGate{}
			prev := p.text.String()
			p.history.start = strings.LastIndexByte(prev, '\n') + 1
			p.history.prose = len(prev) > p.history.start
			for _, line := range strings.Split(prev[:p.history.start], "\n") {
				if strings.ContainsAny(line, "`~") {
					p.history.md.Inspect(line)
				}
			}
		}
		return p.history.push(p, s, false)
	}
	return p.emit(s)
}
func (p *Pipeline) emit(s string) error {
	if s == "" {
		return nil
	}
	if err := p.ctx.Err(); err != nil {
		return err
	}
	p.text.append(s)
	if p.send == nil {
		return nil
	}
	if p.candidate && !p.visible {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		p.visible = true
		s = p.text.String()
	}
	return p.send(s)
}
func (p *Pipeline) Push(chunk string) error {
	if err := p.ctx.Err(); err != nil {
		return err
	}
	s := p.pending + chunk
	p.pending = ""
	// Retain only a possible incomplete UTF-8 code point.
	end := len(s)
	for end > 0 && len(s)-end < 3 && !utf8.RuneStart(s[end-1]) {
		end--
	}
	if end > 0 && !utf8.FullRuneInString(s[end-1:]) {
		end--
		p.pending = s[end:]
		s = s[:end]
	}
	if !utf8.ValidString(s) {
		return errors.New("invalid answer encoding")
	}
	if s == "" {
		return nil
	}
	return p.scanner.Push(s)
}

// OnlyReplacements distinguishes a server-masked row from a literal dash.
func (p *Pipeline) OnlyReplacements() bool {
	return p.history != nil && p.history.replaced && strings.Trim(p.text.String(), " \t\r\n|:—-") == ""
}

// FinishText flushes the stream before downstream verification selects the final citations.
func (p *Pipeline) FinishText() (string, error) {
	if err := p.ctx.Err(); err != nil {
		return "", err
	}
	if p.pending != "" {
		return "", errors.New("incomplete answer encoding")
	}
	if err := p.scanner.Flush(); err != nil {
		return "", err
	}
	if p.history != nil {
		if err := p.history.push(p, "", true); err != nil {
			return "", err
		}
	}
	return p.text.String(), nil
}
func (p *Pipeline) Finish() (string, []chat.Citation, error) {
	text, err := p.FinishText()
	if err != nil {
		return "", nil, err
	}
	return text, p.refs.Sources(text), nil
}
func Deliver(ctx context.Context, refs *citation.Registry, s string, send func(string) error) (string, []chat.Citation, error) {
	p := New(ctx, refs, send)
	if err := p.Push(s); err != nil {
		return "", nil, err
	}
	return p.Finish()
}

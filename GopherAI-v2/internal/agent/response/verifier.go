package response

import (
	"GopherAI/common/metrics"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/tool"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Unit is valid for one synchronous call. Mixed rows match their trusted
// cells before checking free text. Never treat a full row as one claim.
type Unit struct {
	PrefixSent bool
	CheckedClaims
	Plain                             string
	Literal, Object, Private, Newline bool
}

// Only the first unconsumed logical unit may own a prefix. A continuation
// or table lookahead delays consumption; it must never advance this cursor.
type prefixProgress struct {
	scanned int
	sent    string
}

func (p *prefixProgress) remaining(raw string, u *Unit) error {
	if p.sent == "" {
		return nil
	}
	rest, ok := strings.CutPrefix(u.Text, p.sent)
	if !ok || !strings.HasPrefix(raw, p.sent) {
		return errors.New("unstable document prefix")
	}
	u.Text = rest
	u.PrefixSent = true
	p.sent = ""
	return nil
}

// Verifier holds only one execution's fixed source view. Clear the cell
// memo after each unit, including on cancellation or a failed write.
type Verifier struct {
	Meter *metrics.Chat
	// Prefix is enabled only on pure document streams without a review.
	Prefix         func(string) error
	delivery       prefixProgress
	waiting        time.Time
	Refs           *citation.Registry
	Route          tool.Routing
	Facts          []evidence.Fact
	Mixed, Objects bool
	KeepLayout     bool
	rawRow         string
	Accept         func(Unit) error
	pending        strings.Builder
	layout         layoutState
	md             MarkdownLine
	object         Control
	last           string
	result         CheckedClaims
}

func (v *Verifier) Claim(s string) CheckedClaims {
	if s != "" && s == v.last {
		return v.result
	}
	start := time.Now()
	checked := v.claim(s)
	v.Meter.Checked(time.Since(start), 0)
	return checked
}

// consume measures the whole unit. Reuse the same verdict there without
// adding the nested cell's duration to the verification total twice.
func (v *Verifier) claim(s string) CheckedClaims {
	if s != "" && s == v.last {
		return v.result
	}
	v.last = s
	v.result = CheckClaims(s, v.Refs, v.Route, v.Facts)
	return v.result
}

func (v *Verifier) resume() {
	if !v.waiting.IsZero() {
		v.Meter.Checked(0, time.Since(v.waiting))
		v.waiting = time.Time{}
	}
}
func (v *Verifier) Push(chunk string) error {
	v.resume()
	for {
		line, rest, next := strings.Cut(chunk, "\n")
		if v.pending.Len()+len(line) > MaxControlBytes && (v.Mixed || v.object.Active() || v.Objects && JSONStart(v.pending.String()+line)) {
			return errors.New("补充内容单行超出限制")
		}
		v.pending.WriteString(line)
		if !next {
			if v.Prefix != nil && v.layout.held == "" && !v.layout.table && v.delivery.sent == "" && !v.object.Active() {
				if err := v.release(); err != nil {
					return err
				}
			}
			if v.Meter != nil && (v.pending.Len() > len(v.delivery.sent) || v.layout.held != "" || v.object.Active()) {
				v.waiting = time.Now()
			}
			return nil
		}
		if err := v.flush(true); err != nil {
			return err
		}
		chunk = rest
	}
}
func (v *Verifier) Pending() bool {
	return v.pending.Len() > 0 || v.layout.held != "" || v.object.Active()
}

func (v *Verifier) Finish() error { v.resume(); return v.flush(false) }

func (v *Verifier) flush(newline bool) error {
	v.delivery.scanned = 0
	line := v.pending.String()
	v.pending.Reset()
	if v.Route.Document == tool.Required && !v.object.Active() {
		return v.layout.feed(v, line, newline)
	}
	return v.consume(line, newline)
}

func (v *Verifier) consume(line string, newline bool) error {
	start := time.Now()
	u := Unit{Newline: newline}
	if !v.object.Active() {
		u.Plain, u.Literal = v.md.Inspect(line)
	}
	if !u.Literal && (v.object.Active() || v.Objects && JSONStart(line)) {
		u.Object = true
		raw, private, ready := v.object.Push(line)
		if !ready {
			if newline {
				return nil
			}
			if v.Mixed {
				if v.object.Active() && v.Route.Document == tool.Required {
					v.object = Control{}
					return nil
				}
				raw, private, ready = v.object.Finish()
				if !ready {
					return nil
				}
			} else {
				raw = "本轮未能核实所需结果。"
			}
		}
		line = raw
		u.Private = v.Mixed && private
	}
	u.Text = line
	if !u.Literal && !u.Private && (!v.Mixed || u.Object) {
		u.CheckedClaims = checkSourceLine(line, v.Refs, v.Route, v.claim)
		if v.rawRow != "" && !u.Rejected {
			if u.Text == line {
				u.Text = v.rawRow
			} else if !strings.HasPrefix(strings.TrimSpace(v.rawRow), "|") {
				// A later delimiter can turn a sent statement into the
				// first cell of a borderless header. Drop the synthetic
				// left edge and any padding introduced by a masked cell
				// on both transports. Never trim bytes of a sent prefix.
				u.Text = strings.TrimLeft(strings.TrimPrefix(u.Text, "|"), " \t")
			}
		}
	}
	raw := line
	if v.rawRow != "" {
		raw = v.rawRow
	}
	if err := v.delivery.remaining(raw, &u); err != nil {
		return err
	}
	v.Meter.Checked(time.Since(start), 0)
	err := v.Accept(u)
	v.last = ""
	v.result = CheckedClaims{}
	return err
}

// Only a complete, exact source statement with a trailing label and a
// following sentence boundary is irreversible. Keep punctuation pending:
// a later rejected suffix can trim it. Preserve the full line for validation.
func (v *Verifier) release() error {
	s := v.pending.String()
	if len(s) < 5 || v.delivery.scanned < 0 {
		return nil
	}
	i := strings.Index(s[v.delivery.scanned:], "]。")
	if i < 0 {
		v.delivery.scanned = max(0, len(s)-len("]。")+1)
		return nil
	}
	i += v.delivery.scanned
	if len(s) <= i+len("]。") {
		return nil
	}
	v.delivery.scanned = -1
	start := time.Now()

	if strings.ContainsAny(s[i+1:], "|`~") {
		return nil
	}
	prefix := s[:i+1]
	first, _ := utf8.DecodeRuneInString(prefix)
	if !(unicode.IsLetter(first) || unicode.IsDigit(first)) || strings.ContainsAny(prefix, "|`~\\<>*_") || strings.Count(prefix, "[") != 1 || strings.Count(prefix, "]") != 1 {
		return nil
	}
	// Inspect a copy, never move the actual fence/link state ahead of flush.
	md := v.md
	if _, literal := md.Inspect(prefix); literal {
		return nil
	}
	if !ExactQuote(prefix, v.Refs) {
		return nil
	}
	c := CheckClaims(prefix, v.Refs, v.Route, v.Facts)
	if c.Rejected || !c.Verified || c.Text != prefix {
		return nil
	}
	v.Meter.Checked(time.Since(start), 0)
	if err := v.Prefix(prefix); err != nil {
		return err
	}
	v.delivery.sent = prefix
	return nil
}

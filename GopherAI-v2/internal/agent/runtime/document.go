package runtime

import (
	"GopherAI/common/metrics"
	"GopherAI/config"
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/evidence"
	"GopherAI/internal/agent/loop"
	"GopherAI/internal/agent/response"
	"GopherAI/internal/agent/tool"
	"GopherAI/internal/llm"
	"context"
	"github.com/cloudwego/eino/components/model"
	"strings"
)

const missingClaim = "本轮没有取得所需的查询结果，无法核实。"

// A pure document answer needs only a complete line, not a second model
// decision. The input pipeline has already resolved split citation markers.
type checkedDocument struct {
	meter      *metrics.Chat
	refs       *citation.Registry
	route      tool.Routing
	facts      []evidence.Fact
	verifier   *response.Verifier
	selectLine func(response.CheckedClaims, bool)
	retained   bool
	out        strings.Builder
	send       func(string) error
}

func (c *checkedDocument) input() *response.Verifier {
	if c.verifier == nil {
		c.verifier = &response.Verifier{Refs: c.refs, Route: c.route, Facts: c.facts, Objects: true, KeepLayout: c.selectLine == nil, Accept: c.accept, Meter: c.meter}
		if c.send != nil && c.selectLine == nil && config.IncrementalDelivery() {
			c.verifier.Prefix = c.emit
		}
	}
	return c.verifier
}
func (c *checkedDocument) push(chunk string) error { return c.input().Push(chunk) }
func (c *checkedDocument) finish() error           { return c.input().Finish() }
func (c *checkedDocument) accept(u response.Unit) error {
	checked, literal, newline := u.CheckedClaims, u.Literal, u.Newline
	var line string
	if c.selectLine != nil {
		c.selectLine(checked, literal)
		return nil
	}
	line = checked.Text
	if !checked.NoContribution && llm.HasVisibleContent(line) || u.PrefixSent {
		c.retained = true
	}
	if checked.Rejected {
		var parts []string
		if checked.Text != "" || u.PrefixSent {
			parts = append(parts, checked.Text)
		}
		parts = append(parts, checked.Originals...)
		line = strings.Join(append(parts, missingClaim), "\n")
	}
	if newline {
		line += "\n"
	}
	return c.emit(line)
}
func (c *checkedDocument) emit(line string) error {
	if c.send != nil && line != "" {
		if err := c.send(line); err != nil {
			return err
		}
	}
	c.out.WriteString(line)
	return nil
}

// Without an observation, verified excerpts can be released as data. Hold
// other candidate text (including an entire JSON object) for one selection.
func guardDocument(ctx context.Context, req RunRequest, decision loop.Result, llm model.ToolCallingChatModel, refs *citation.Registry, tokens *int, text string, pages []string) (string, error) {
	var keep []string
	missing := false
	review := explanationReview{active: true}
	doc := checkedDocument{meter: metrics.From(ctx), refs: refs, route: req.Route, facts: decision.Facts}
	doc.selectLine = func(c response.CheckedClaims, literal bool) {
		line := c.Text
		if c.NoContribution {
			keep = append(keep, line)
			return
		}
		if literal || refs.HasExactJSON(line) {
			review.retained = true
			keep = append(keep, line)
			return
		}
		if !c.Verified {
			if prefix, tail, ok := response.SplitQuotedPrefix(line, refs); ok {
				review.retained = true
				keep = append(keep, prefix)
				line = tail
			}
		}
		if review.table(line, refs, nil, pages...) {
			return
		}
		historyOK, invalid := response.ExplanationStatus(req.Route, line, refs, pages)
		if c.Rejected || invalid {
			keep = append(keep, c.Originals...)
			if !missing {
				keep = append(keep, missingClaim)
				missing = true
			}
			if invalid || line == "" {
				return
			}
		}
		if strings.TrimSpace(line) != "" {
			if !c.Verified && review.holdExplanation(line, refs, historyOK) {
				return
			}
			review.retained = true
		}
		keep = append(keep, line)
	}
	if err := doc.push(text); err != nil {
		return "", err
	}
	if err := doc.finish(); err != nil {
		return "", err
	}
	if err := review.publish(ctx, llm, decision.CanReview, req.Scope.RequestID, req.Question, keep, tokens, func(s string, _ bool) error { keep = append(keep, s); return nil }); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	out := strings.Join(keep, "\n")
	if strings.TrimSpace(out) == "" {
		out = missingClaim
	}
	return out, nil
}

package llm

import (
	"GopherAI/common/metrics"
	"context"
	"errors"
	"fmt"
	adapter "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/google/uuid"
	api "github.com/meguminnnnnnnnn/go-openai"
	"log"
	"math/rand/v2"
	"net"
	"strings"
	"time"
)

func size(v, d int) int {
	if v <= 0 {
		return d
	}
	return min(v, 1024)
}
func (m *ManagedChatModel) acquire(ctx context.Context, s metrics.ModelStage) (func(), error) {
	var class chan struct{}
	if s == metrics.Summary {
		class = m.summary
	} else if s == metrics.ImageDescription {
		class = m.image
	}
	if class != nil {
		select {
		case class <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if m.global != nil {
		select {
		case m.global <- struct{}{}:
		case <-ctx.Done():
			if class != nil {
				<-class
			}
			return nil, ctx.Err()
		}
	}
	return func() {
		if m.global != nil {
			<-m.global
		}
		if class != nil {
			<-class
		}
	}, nil
}

var ErrRetryWindow = errors.New("insufficient time for model retry")

type retryError struct{ error }

// EINO converts a provider APIError to its own type, but can also pass
// through SDK request errors. Inspect the error chain before deciding policy.
type providerDetails struct {
	status              int
	code, kind, message string
}

func inspectProvider(err error) providerDetails {
	var e *adapter.APIError
	var a *api.APIError
	var r *api.RequestError
	switch {
	case errors.As(err, &e) && e != nil:
		return providerDetails{e.HTTPStatusCode, fmt.Sprint(e.Code), fmt.Sprint(e.Type), e.Message}
	case errors.As(err, &a) && a != nil:
		return providerDetails{a.HTTPStatusCode, fmt.Sprint(a.Code), fmt.Sprint(a.Type), a.Message}
	case errors.As(err, &r) && r != nil:
		return providerDetails{status: r.HTTPStatusCode, message: r.Error()}
	}
	return providerDetails{}
}

// ProviderIssue is shared by retry, optional inference and failure delivery.
// Never expose the provider's original error message in a stored response.
type ProviderIssue uint8

const (
	ProviderUnknown ProviderIssue = iota
	ProviderAuth
	ProviderQuota
	ProviderLimited
	ProviderUnavailable
)

func ClassifyProvider(err error) ProviderIssue { return inspectProvider(err).issue() }

// Only explicit account limits are permanent. A per-minute quota is a
// rate limit, and a load balancer failure says nothing about the account.
func (p providerDetails) issue() ProviderIssue {
	switch p.status {
	case 0:
		return ProviderUnknown
	case 401, 403:
		return ProviderAuth
	case 402:
		return ProviderQuota
	}
	// Some gateways wrap an account error in a generic 429 envelope.
	// Collect both structured fields before acting on rate-limit hints.
	limited := false
	for _, field := range []string{p.code, p.kind} {
		switch strings.ToLower(strings.TrimSpace(field)) {
		case "balance", "insufficient_balance", "insufficient_quota", "billing_hard_limit_reached", "payment_required", "余额不足", "配额不足", "额度不足", "配额耗尽", "额度耗尽", "额度用尽", "欠费":
			return ProviderQuota
		case "rate_limit", "rate_limit_exceeded", "too_many_requests", "requests_per_minute", "tokens_per_minute":
			limited = true
		}
	}
	switch p.status {
	case 500, 502, 503, 504:
		return ProviderUnavailable
	}
	msg := strings.ToLower(p.message)
	if hasTerm(msg, "insufficient balance", "insufficient_balance", "insufficient credits", "billing hard limit", "account balance exhausted", "余额不足", "欠费") {
		return ProviderQuota
	}
	if p.status == 429 && (limited || hasTerm(msg, "per minute", "per second", "per hour", "requests_per_minute", "tokens_per_minute", "每分钟", "每秒", "每小时")) {
		return ProviderLimited
	}
	if hasTerm(msg, "insufficient quota", "insufficient_quota", "配额不足", "额度不足", "配额耗尽", "额度耗尽", "额度用尽") {
		return ProviderQuota
	}
	if p.status == 429 {
		return ProviderLimited
	}
	return ProviderUnknown
}

func hasTerm(message string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(message, term) {
			return true
		}
	}
	return false
}

func IsProviderAuthError(err error) bool { return ClassifyProvider(err) == ProviderAuth }

func transient(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	p := inspectProvider(err)
	switch p.issue() {
	case ProviderLimited, ProviderUnavailable:
		return p.status != 500 && !strings.Contains(strings.ToLower(p.code+" "+p.kind+" "+err.Error()), "retry-after")
	case ProviderUnknown:
		var netErr *net.OpError
		return errors.As(err, &netErr) && netErr.Op == "dial"
	}
	return false
}
func (m *ManagedChatModel) attempt(ctx context.Context, submit func(metrics.ModelStage, int, int) error) error {
	stage, ok := ctx.Value(stageKey{}).(metrics.ModelStage)
	if !ok {
		stage = metrics.FinalAnswer
	}
	meter := metrics.From(ctx)
	call := meter.NextLogical()
	id := uuid.NewString()
	for n := 1; ; n++ {
		start := time.Now()
		err := submit(stage, call, n)
		log.Printf("gateway call=%s logical_call_no=%d stage=%d attempt=%d elapsed_ms=%d success=%t", id, call, stage, n, time.Since(start).Milliseconds(), err == nil)
		if ctx.Err() != nil {
			meter.Gateway("cancel", 0)
			return ctx.Err()
		}
		retry, ok := err.(retryError)
		if !ok {
			if errors.Is(err, errOptions) {
				meter.Gateway("reject", 0)
			}
			return err
		}
		p := m.policy
		if !p.RetryEnabled || p.MaxAttempts == 1 || n >= 2 || stage == metrics.Summary || stage == metrics.AnswerFallback || stage == metrics.AnswerReview {
			return retry.error
		}
		base := p.RetryBaseDelayMs
		if base <= 0 {
			base = 200
		}
		ceiling := p.RetryMaxDelayMs
		if ceiling <= 0 {
			ceiling = 2000
		}
		wait := time.Duration(min(float64(ceiling), float64(base)*(1+min(1, max(0, p.RetryJitter))*rand.Float64()))) * time.Millisecond
		if end, ok := ctx.Deadline(); ok && time.Until(end) <= wait {
			if stage == metrics.ToolDecision {
				return errors.Join(ErrRetryWindow, retry.error)
			}
			return retry.error
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
			meter.Gateway("retry", 0)
		}
	}
}

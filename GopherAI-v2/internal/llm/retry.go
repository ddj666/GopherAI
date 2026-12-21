package llm

import (
	"GopherAI/common/metrics"
	"context"
	"errors"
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

func transient(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var netErr *net.OpError
	if errors.As(err, &netErr) && netErr.Op == "dial" {
		return true
	}
	var a *api.APIError
	var r *api.RequestError
	status := 0
	if errors.As(err, &a) {
		status = a.HTTPStatusCode
	} else if errors.As(err, &r) {
		status = r.HTTPStatusCode
	}
	msg := strings.ToLower(err.Error())
	for _, k := range []string{"balance", "quota", "billing", "余额", "retry-after"} {
		if strings.Contains(msg, k) {
			return false
		}
	}
	return status == 429 || status == 502 || status == 503 || status == 504
}
func (m *ManagedChatModel) attempt(ctx context.Context, submit func() error) error {
	stage, ok := ctx.Value(stageKey{}).(metrics.ModelStage)
	if !ok {
		stage = metrics.FinalAnswer
	}
	meter := metrics.From(ctx)
	meter.Gateway("logical", 0)
	id := uuid.NewString()
	for n := 1; ; n++ {
		start := time.Now()
		err := submit()
		log.Printf("gateway call=%s stage=%d attempt=%d elapsed_ms=%d success=%t", id, stage, n, time.Since(start).Milliseconds(), err == nil)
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
		if !p.RetryEnabled || p.MaxAttempts == 1 || n >= 2 || stage == metrics.Summary || stage == metrics.AnswerFallback {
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

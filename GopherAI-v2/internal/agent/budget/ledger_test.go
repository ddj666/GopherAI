package budget

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"GopherAI/common/metrics"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func fixture() (context.Context, *ledger) {
	l := &ledger{policy: Policy{Enabled: true, Context: 32000, Safety: 1500, Answer: 3500, Input: 96000, Output: 12000, Summary: 3500}}
	return context.WithValue(context.Background(), ledgerKey{}, l), l
}

func TestConcurrentImageReserve(t *testing.T) {
	ctx, l := fixture()
	l.policy.Output = l.policy.Answer + 512
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, finish, err := Reserve(ctx, metrics.ImageDescription, []*schema.Message{schema.UserMessage("描述")}, nil)
			if err == nil {
				accepted.Add(1)
				finish(nil)
			} else if !errors.Is(err, ErrLimit) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 1 || l.output != 512 || l.input <= 0 {
		t.Fatal("missing usage must retain exactly one reservation")
	}
	_, finish, err := Reserve(ctx, metrics.FinalAnswer, []*schema.Message{schema.UserMessage("回答")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	finish(&metrics.Usage{Input: 10, Output: 30})
	finish(nil)
	if l.output != 542 {
		t.Fatal("final settlement applied more than once")
	}
}

func TestContextAndCumulativeBounds(t *testing.T) {
	ctx, l := fixture()
	msgs := []*schema.Message{schema.UserMessage("hello")}
	tokens, _ := Estimate(msgs)
	l.input = l.policy.Input - tokens
	if _, _, err := Reserve(ctx, metrics.ToolDecision, msgs, nil); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	_, finish, err := Reserve(ctx, metrics.FinalAnswer, msgs, nil)
	if err != nil {
		t.Fatal(err)
	}
	finish(nil)
	if _, _, err := Reserve(ctx, metrics.AnswerFallback, msgs, nil); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	ctx, l = fixture()
	l.policy.Context = l.policy.Safety + l.policy.Answer + tokens
	ctx = WithTools(ctx, []*schema.ToolInfo{{Name: "get_weather", Desc: "天气"}})
	if _, _, err := Reserve(ctx, metrics.FinalAnswer, msgs, nil); !errors.Is(err, ErrLimit) {
		t.Fatal("missing tool cost")
	}
	if l.input != 0 || l.output != 0 {
		t.Fatal("rejection must not consume budget")
	}
}

func TestTwoImageRequestsAndSummary(t *testing.T) {
	ctx, l := fixture()
	l.policy.Output = l.policy.Answer + 512
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := Reserve(canceled, metrics.ImageDescription, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			_, done, err := Reserve(ctx, metrics.ImageDescription, []*schema.Message{schema.UserMessage("image")}, nil)
			if err == nil {
				done(nil)
			}
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, ErrLimit) || b == nil && errors.Is(a, ErrLimit)) {
		t.Fatal(a, b)
	}
	t.Log("two requests, one accepted, one denied, reserved", l.input, l.output)
	_, done, err := Reserve(Start(ctx, "summary", ""), metrics.Summary, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	done(&metrics.Usage{Input: 123, Output: 200})
	if l.output != 512 || l.input >= 123 {
		t.Fatal("summary charged to chat")
	}
	if _, _, err = Reserve(ctx, metrics.ToolDecision, nil, nil); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	_, done, err = Reserve(ctx, metrics.FinalAnswer, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	done(&metrics.Usage{Input: 50, Output: 20})
	if l.output != 532 {
		t.Fatal(l.output)
	}
}

func Reserve(ctx context.Context, stage metrics.ModelStage, m []*schema.Message, o []model.Option) ([]model.Option, func(*metrics.Usage), error) {
	opts, settle, _, err := Hold(ctx, stage, m, o)
	return opts, settle, err
}

package llm

import (
	"GopherAI/internal/llm/observation"
	"context"
	"errors"
	"io"
	"sync"

	"GopherAI/common/metrics"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type streamSettlement struct {
	closeOnce sync.Once
	done      chan struct{}
	usage     *metrics.Usage
}

// OpenStreamWithUsage publishes the settled usage only after the pump exits.
// Call close after EOF, or early to interrupt a blocked producer.
func OpenStreamWithUsage(ctx context.Context, m *ManagedChatModel, msgs []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], func() *metrics.Usage, error) {
	receipt := &streamSettlement{done: make(chan struct{})}
	// Keep provider cancellation and reader-close callbacks on a private
	// child rather than registering both on a shared parent.
	child, cancel := context.WithCancel(ctx)
	reader, err := m.stream(child, receipt, msgs, opts...)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return reader, func() *metrics.Usage {
		receipt.closeOnce.Do(func() { cancel(); reader.Close(); <-receipt.done })
		return receipt.usage
	}, nil
}

func (m *ManagedChatModel) Stream(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return m.stream(ctx, nil, msgs, opts...)
}
func (m *ManagedChatModel) stream(ctx context.Context, receipt *streamSettlement, msgs []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	child, cancel := context.WithCancel(ctx)
	var up *schema.StreamReader[*schema.Message]
	var raw *observation.Capture
	var finish func(*metrics.Usage, error)
	err := m.attempt(child, func(stage metrics.ModelStage, call, n int) error {
		trace := metrics.From(child).StartAttempt(stage, call, n)
		options, settle, e := m.begin(child, trace, msgs, opts)
		if e != nil {
			trace.Finish(nil, e, false)
			return e
		}
		finish = func(u *metrics.Usage, err error) { settle(u); trace.Finish(u, err, true) }
		var attempt context.Context
		attempt, raw = observation.BeginAttempt(child, stage, n)
		raw.LogicalCallNo = call
		up, e = m.base.Stream(attempt, msgs, options...)
		e = providerFailure(child, e)
		if e != nil {
			finish(nil, e)
			if up == nil && !raw.RetryAfter.Load() && transient(e) {
				return retryError{e}
			}
		}
		return e
	})
	if err == nil && up == nil {
		err = errors.New("model returned no stream")
	}
	if err != nil {
		cancel()
		// Cancellation can win after the provider returns but before the pump starts.
		if up != nil {
			up.Close()
		}
		if finish != nil {
			finish(nil, err)
		}
		return nil, err
	}
	down, writer := schema.Pipe[*schema.Message](0)
	down.SetAutomaticClose()
	stop := context.AfterFunc(ctx, down.Close)
	go func() {
		if receipt != nil {
			defer close(receipt.done)
		}
		defer writer.Close()
		defer stop()
		var sdk observation.SDK
		var terminal error
		for {
			msg, e := up.Recv()
			if e != nil {
				if e != io.EOF {
					terminal = providerFailure(child, e)
				} else if ctx.Err() != nil {
					terminal = ctx.Err()
				}
				break
			}
			if msg == nil {
				continue
			}
			observeSDK(&sdk, msg)
			if writer.Send(msg, nil) {
				terminal = context.Canceled
				break
			}
		}
		cancel()
		up.Close()
		settled := raw.Settle(sdk)
		finish(settled, terminal)
		if receipt != nil && terminal == nil {
			receipt.usage = settled
		}
		if terminal != nil {
			writer.Send(nil, terminal)
		}
	}()
	return down, nil
}

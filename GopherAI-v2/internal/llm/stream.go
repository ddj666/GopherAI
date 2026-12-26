package llm

import (
	"context"
	"errors"
	"io"
	"sync"

	"GopherAI/common/metrics"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

type streamKey struct{}

// OpenStream pairs cancellation with closing the consumer and joining the pump.
// Close must also interrupt an upstream Recv waiting for its next frame.
func OpenStream(ctx context.Context, m *ManagedChatModel, msgs []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], func(), error) {
	done := make(chan struct{})
	child, cancel := context.WithCancel(context.WithValue(ctx, streamKey{}, done))
	reader, err := m.Stream(child, msgs, opts...)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return reader, sync.OnceFunc(func() { cancel(); reader.Close(); <-done }), nil
}

func (m *ManagedChatModel) Stream(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	child, cancel := context.WithCancel(ctx)
	var up *schema.StreamReader[*schema.Message]
	var finish func(*metrics.Usage)
	err := m.attempt(child, func() error {
		options, settle, e := m.begin(child, msgs, opts)
		if e != nil {
			return e
		}
		finish = settle
		up, e = m.base.Stream(child, msgs, options...)
		e = providerFailure(child, e)
		if e != nil {
			finish(nil)
			if up == nil && transient(e) {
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
			finish(nil)
		}
		return nil, err
	}
	down, writer := schema.Pipe[*schema.Message](0)
	down.SetAutomaticClose()
	stop := context.AfterFunc(ctx, down.Close)
	go func() {
		if done, ok := ctx.Value(streamKey{}).(chan struct{}); ok {
			defer close(done)
		}
		defer writer.Close()
		defer stop()
		var usage *metrics.Usage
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
			if u := ModelUsage(msg); u != nil {
				usage = u
			}
			if writer.Send(msg, nil) {
				break
			}
		}
		cancel()
		up.Close()
		finish(usage)
		if terminal != nil {
			writer.Send(nil, terminal)
		}
	}()
	return down, nil
}

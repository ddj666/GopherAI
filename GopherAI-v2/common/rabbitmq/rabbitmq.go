package rabbitmq

import (
	"GopherAI/config"
	"context"
	"log"
	"math/rand/v2"
	"time"
)

func Start(cfg config.Rabbitmq, service Handler) (func() error, error) {
	if !cfg.Enabled {
		return func() error { return nil }, nil
	}
	var first *receiver
	if cfg.Required {
		var err error
		first, err = connect(cfg, messageQueue)
		if err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); run(ctx, cfg, service, first) }()
	return func() error { cancel(); <-done; return nil }, nil
}

func run(ctx context.Context, cfg config.Rabbitmq, service Handler, r *receiver) {
	name := messageQueue
	if r != nil {
		name = r.queue
	}
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			if r != nil {
				r.close()
			}
			return
		}
		if r == nil {
			var e error
			r, e = connect(cfg, name)
			if e != nil {
				log.Print("mq_connect_failed")
			} else {
				log.Print("mq_reconnected")
			}
		}
		if r != nil {
			started := time.Now()
			r.listen(ctx, service, cfg.MaxRetries)
			r.close()
			r = nil
			if time.Since(started) > 30*time.Second {
				backoff = time.Second
			}
			if ctx.Err() != nil {
				return
			}
			log.Print("mq_disconnected")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff + rand.N(250*time.Millisecond)):
		}
		backoff = min(30*time.Second, 2*backoff)
	}
}

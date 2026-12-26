package rabbitmq

import (
	"GopherAI/internal/domain/external"
	"GopherAI/internal/domain/storage"
	"context"
	"errors"
	"github.com/streadway/amqp"
	"log"
	"time"
)

func (r *receiver) listen(ctx context.Context, h Handler, retries int) {
	for {
		select {
		case <-ctx.Done():
			return
		case m, ok := <-r.deliveries:
			if !ok || ctx.Err() != nil {
				return
			}
			if !r.handle(ctx, h, m, retries) {
				return
			}
		}
	}
}

// On any ambiguous outcome close this connection with the delivery unacked.
// Only one failed delivery can be awaiting a publish confirm at a time.
func (r *receiver) handle(ctx context.Context, h Handler, m amqp.Delivery, retries int) bool {
	delays := [...]time.Duration{500 * time.Millisecond, 2 * time.Second, 5 * time.Second}
	for attempt := 0; ; attempt++ {
		// Drain the current transaction on shutdown, but do not accept new work.
		txn, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		result, err := h.Consume(txn, m.MessageId, m.Body)
		done()
		if err == nil {
			if result.Legacy {
				log.Print("mq_legacy_without_id")
			}
			if result.Duplicate {
				log.Print("mq_duplicated")
			}
			if !r.ack(m) {
				return false
			}
			log.Print("mq_consumed")
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		temporary := errors.Is(err, storage.ErrTemporary) || errors.Is(err, context.DeadlineExceeded)
		if !temporary || attempt >= retries {
			reason := "storage"
			if errors.Is(err, external.ErrInvalid) {
				reason = "invalid"
			} else if errors.Is(err, external.ErrConflict) {
				reason = "conflict"
			}
			if !r.isolate(ctx, m, reason) {
				log.Print("mq_quarantine_unconfirmed")
				return false
			}
			log.Printf("mq_dead_lettered reason=%s retries=%d", reason, attempt)
			return r.ack(m)
		}
		log.Printf("mq_retried attempt=%d", attempt+1)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(delays[min(attempt, 2)]):
		}
	}
}

func (r *receiver) ack(m amqp.Delivery) bool {
	timer := time.AfterFunc(3*time.Second, func() { _ = r.wire.Close() })
	defer timer.Stop()
	return m.Ack(false) == nil
}

func (r *receiver) isolate(ctx context.Context, m amqp.Delivery, reason string) bool {
	timer := time.AfterFunc(5*time.Second, func() { _ = r.wire.Close() })
	defer timer.Stop()
	e := r.publisher.Publish("", r.queue+".dead", true, false, amqp.Publishing{ContentType: m.ContentType, MessageId: m.MessageId, DeliveryMode: amqp.Persistent, Body: m.Body, Headers: amqp.Table{"reason": reason}})
	if e != nil {
		return false
	}
	select {
	case <-ctx.Done():
		return false
	case <-r.returns:
		return false
	case confirmation, ok := <-r.confirms:
		if !ok || !confirmation.Ack {
			return false
		}
		// A mandatory return is dispatched before its confirm, including when
		// both buffered notifications are ready at the same time.
		select {
		case <-r.returns:
			return false
		default:
			return true
		}
	}
}

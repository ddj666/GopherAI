package rabbitmq

import (
	"GopherAI/config"
	"GopherAI/internal/domain/external"
	"GopherAI/internal/domain/storage"
	"context"
	"github.com/google/uuid"
	"github.com/streadway/amqp"
	"net"
	"os"
	"testing"
	"time"
)

type callback func() error

func (f callback) Consume(context.Context, string, []byte) (external.Result, error) {
	return external.Result{}, f()
}
func TestV232Startup(t *testing.T) {
	c := config.Rabbitmq{Enabled: true, RabbitmqHost: "127.0.0.1", RabbitmqPort: 1, Required: true}
	if stop, e := Start(c, nil); e == nil {
		stop()
		t.Fatal("required queue")
	}
	c.Required = false
	stop, e := Start(c, nil)
	if e != nil {
		t.Fatal(e)
	}
	stop()
	c.Enabled = false
	stop, e = Start(c, nil)
	if e != nil {
		t.Fatal(e)
	}
	stop()
}

// Use only a disposable broker without any other Message consumers.
func TestV232Broker(t *testing.T) {
	host := os.Getenv("GOPHERAI_TEST_AMQP_HOST")
	if host == "" {
		t.Skip("isolated RabbitMQ not configured")
	}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	uri := "amqp://" + net.JoinHostPort(host, "5672")
	u, e := amqp.ParseURI(uri)
	must(e)
	cfg := config.Rabbitmq{Enabled: true, RabbitmqHost: host, RabbitmqPort: 5672, RabbitmqUsername: u.Username, RabbitmqPassword: u.Password, PrefetchCount: 1}
	control, e := amqp.Dial(uri)
	must(e)
	defer control.Close()
	ch, e := control.Channel()
	must(e)
	name := "gopherai.test." + uuid.NewString()
	deadQueue := name + ".dead"
	defer func() {
		_, _ = ch.QueueDelete(name, true, true, false)
		_, _ = ch.QueueDelete(deadQueue, true, true, false)
	}()
	open := func() *receiver { r, e := connect(cfg, name); must(e); return r }
	send := func() { must(ch.Publish("", name, true, false, amqp.Publishing{Body: []byte("{")})) }
	take := func(r *receiver) amqp.Delivery {
		select {
		case d := <-r.deliveries:
			if len(d.Body) == 0 {
				t.Fatal("empty delivery")
			}
			return d
		case <-time.After(5 * time.Second):
			t.Fatal("no delivery")
			return amqp.Delivery{}
		}
	}
	ctx := t.Context()
	r := open()
	send()
	attempts := 0
	if !r.handle(ctx, callback(func() error {
		attempts++
		if attempts == 1 {
			return storage.ErrTemporary
		}
		return nil
	}), take(r), 1) || attempts != 2 {
		t.Fatal("retry")
	}
	send()
	bad := callback(func() error { return external.ErrInvalid })
	if !r.handle(ctx, bad, take(r), 0) {
		t.Fatal("failed quarantine")
	}
	m, ok, e := ch.Get(deadQueue, true)
	must(e)
	if !ok || string(m.Body) != "{" || m.Headers["reason"] != "invalid" {
		t.Fatal("quarantine")
	}
	_, e = ch.QueueDelete(deadQueue, true, true, false)
	must(e)
	send()
	if r.handle(ctx, bad, take(r), 0) {
		t.Fatal("acked unroutable message")
	}
	r.close()
	r = open()
	d := take(r)
	if !d.Redelivered {
		t.Fatal("lost redelivery")
	}
	must(d.Ack(false))
	resumed := make(chan struct{}, 1)
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(c, cfg, callback(func() error { resumed <- struct{}{}; return nil }), r)
	}()
	_ = r.wire.Close()
	send()
	select {
	case <-resumed:
	case <-time.After(8 * time.Second):
		t.Fatal("failed reconnect")
	}
	cancel()
	<-done
}

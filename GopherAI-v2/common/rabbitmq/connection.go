package rabbitmq

import (
	"GopherAI/config"
	"errors"
	"github.com/streadway/amqp"
	"net"
	"net/url"
	"strconv"
	"time"
)

const messageQueue = "Message"

type receiver struct {
	queue      string
	wire       net.Conn
	conn       *amqp.Connection
	deliveries <-chan amqp.Delivery
	publisher  *amqp.Channel
	confirms   <-chan amqp.Confirmation
	returns    <-chan amqp.Return
}

func connect(cfg config.Rabbitmq, name string) (*receiver, error) {
	username, usernameErr := url.PathUnescape(cfg.RabbitmqUsername)
	password, passwordErr := url.PathUnescape(cfg.RabbitmqPassword)
	if usernameErr != nil || passwordErr != nil {
		return nil, errors.New("RabbitMQ credentials contain invalid URL escaping")
	}
	address := "amqp://" + net.JoinHostPort(cfg.RabbitmqHost, strconv.Itoa(cfg.RabbitmqPort)) + "/" + cfg.RabbitmqVhost
	var wire net.Conn
	conn, err := amqp.DialConfig(address, amqp.Config{
		Dial: func(network, addr string) (net.Conn, error) {
			c, e := amqp.DefaultDial(4*time.Second)(network, addr)
			wire = c
			return c, e
		},
		SASL:      []amqp.Authentication{&amqp.PlainAuth{Username: username, Password: password}},
		Heartbeat: 10 * time.Second,
		Locale:    "en_US",
	})
	if err != nil {
		if wire != nil {
			_ = wire.Close()
		}
		return nil, errors.New("connect RabbitMQ failed")
	}

	r := &receiver{wire: wire, conn: conn, queue: name}
	fail := func(e error) (*receiver, error) { r.close(); return nil, e }
	timer := time.AfterFunc(6*time.Second, func() { _ = wire.Close() })
	defer timer.Stop()
	channel, err := conn.Channel()
	if err != nil {
		return fail(err)
	}

	if _, err := channel.QueueInspect(name); err != nil {
		var reply *amqp.Error
		if !errors.As(err, &reply) || reply.Code != amqp.NotFound {
			return fail(err)
		}
		// A passive lookup closes its channel when the queue is absent.
		channel, err = conn.Channel()
		if err != nil {
			return fail(err)
		}
		if _, err := channel.QueueDeclare(name, true, false, false, false, nil); err != nil {
			return fail(err)
		}
	}

	if _, e := channel.QueueDeclare(name+".dead", true, false, false, false, nil); e != nil {
		return fail(e)
	}
	if e := channel.Qos(cfg.PrefetchCount, 0, false); e != nil {
		return fail(e)
	}
	r.publisher, err = conn.Channel()
	if err != nil {
		return fail(err)
	}
	if err = r.publisher.Confirm(false); err != nil {
		return fail(err)
	}
	r.confirms = r.publisher.NotifyPublish(make(chan amqp.Confirmation, 1))
	r.returns = r.publisher.NotifyReturn(make(chan amqp.Return, 1))
	r.deliveries, err = channel.Consume(name, "", false, false, false, false, nil)
	if err != nil {
		return fail(err)
	}
	return r, nil
}

func (r *receiver) close() {
	timer := time.AfterFunc(2*time.Second, func() { _ = r.wire.Close() })
	defer timer.Stop()
	_ = r.conn.Close()
}

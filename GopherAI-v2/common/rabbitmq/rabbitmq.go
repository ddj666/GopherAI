package rabbitmq

import (
	"GopherAI/config"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/streadway/amqp"
	"gorm.io/gorm"
)

func Start(cfg config.Rabbitmq, db *gorm.DB) (func() error, error) {
	username, usernameErr := url.PathUnescape(cfg.RabbitmqUsername)
	password, passwordErr := url.PathUnescape(cfg.RabbitmqPassword)
	if usernameErr != nil || passwordErr != nil {
		return nil, errors.New("RabbitMQ credentials contain invalid URL escaping")
	}
	address := "amqp://" + net.JoinHostPort(cfg.RabbitmqHost, strconv.Itoa(cfg.RabbitmqPort)) + "/" + cfg.RabbitmqVhost
	conn, err := amqp.DialConfig(address, amqp.Config{
		SASL:      []amqp.Authentication{&amqp.PlainAuth{Username: username, Password: password}},
		Heartbeat: 10 * time.Second,
		Locale:    "en_US",
	})
	if err != nil {
		return nil, fmt.Errorf("connect RabbitMQ: %w", err)
	}
	deliveries, err := messageDeliveries(conn)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("start RabbitMQ consumer: %w", err)
	}

	workerCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for msg := range deliveries {
			if workerCtx.Err() != nil {
				return
			}
			msgCtx, cancelMessage := context.WithTimeout(workerCtx, 30*time.Second)
			err := storeMessage(msgCtx, db, msg.Body)
			cancelMessage()
			if err != nil && workerCtx.Err() == nil {
				log.Printf("consume RabbitMQ message: %v", err)
			}
		}
	}()
	return func() error {
		cancel()
		err := conn.Close()
		<-done
		if errors.Is(err, amqp.ErrClosed) {
			return nil
		}
		return err
	}, nil
}

func messageDeliveries(conn *amqp.Connection) (<-chan amqp.Delivery, error) {
	channel, err := conn.Channel()
	if err != nil {
		return nil, err
	}
	const name = "Message"
	if _, err := channel.QueueInspect(name); err != nil {
		var reply *amqp.Error
		if !errors.As(err, &reply) || reply.Code != amqp.NotFound {
			return nil, err
		}
		// A passive lookup closes its channel when the queue is absent.
		channel, err = conn.Channel()
		if err != nil {
			return nil, err
		}
		if _, err := channel.QueueDeclare(name, true, false, false, false, nil); err != nil {
			return nil, err
		}
	}
	return channel.Consume(name, "", true, false, false, false, nil)
}

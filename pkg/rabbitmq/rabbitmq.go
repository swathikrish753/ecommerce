// Package rabbitmq wraps amqp091-go with the two things every service needs:
// a connection that is verified before we report ready, and a publisher that
// waits for the broker to confirm each message.
package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Connect dials the broker. A successful AMQP handshake (auth + vhost open)
// is the RabbitMQ equivalent of the Ping our other pkg clients do.
// Caller is responsible for conn.Close() on shutdown.
func Connect(url string) (*amqp.Connection, error) {
	conn, err := amqp.DialConfig(url, amqp.Config{
		Heartbeat: 10 * time.Second, // detect a dead broker or half-open TCP within ~20s
		Locale:    "en_US",
		Dial:      amqp.DefaultDial(5 * time.Second),
	})
	if err != nil {
		return nil, fmt.Errorf("dial rabbitmq: %w", err)
	}
	return conn, nil
}

var ErrNotConfirmed = errors.New("broker did not confirm publish")

// Message is what a service hands to Publish. Body is already-encoded JSON.
type Message struct {
	ID      string // AMQP message-id: lets consumers deduplicate
	Type    string // AMQP type: usually the routing key
	Body    []byte
	Headers amqp.Table
}

// Publisher publishes to one exchange on its own channel, in confirm mode.
// An AMQP channel is not safe for concurrent publishing, so a mutex serialises it.
type Publisher struct {
	mu       sync.Mutex
	ch       *amqp.Channel
	exchange string
}

// NewPublisher opens a channel, declares the exchange (a no-op if it already
// exists with the same settings) and turns on publisher confirms.
// Pass exchange "" to publish straight to a queue via the default exchange.
func NewPublisher(conn *amqp.Connection, exchange string) (*Publisher, error) {
	ch, err := conn.Channel()
	if err != nil {
		return nil, fmt.Errorf("open channel: %w", err)
	}
	if exchange != "" {
		if err := ch.ExchangeDeclare(exchange, amqp.ExchangeTopic, true, false, false, false, nil); err != nil {
			_ = ch.Close()
			return nil, fmt.Errorf("declare exchange %s: %w", exchange, err)
		}
	}
	if err := ch.Confirm(false); err != nil {
		_ = ch.Close()
		return nil, fmt.Errorf("enable confirms: %w", err)
	}
	return &Publisher{ch: ch, exchange: exchange}, nil
}

// Publish sends a persistent message and blocks until the broker acks it
// (it is then safely on disk for durable queues) or ctx ends.
func (p *Publisher) Publish(ctx context.Context, routingKey string, m Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	dc, err := p.ch.PublishWithDeferredConfirmWithContext(ctx, p.exchange, routingKey, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent, // survive a broker restart (queue must be durable too)
		MessageId:    m.ID,
		Type:         m.Type,
		Timestamp:    time.Now().UTC(),
		Headers:      m.Headers,
		Body:         m.Body,
	})
	if err != nil {
		return fmt.Errorf("publish %s: %w", routingKey, err)
	}
	ok, err := dc.WaitContext(ctx)
	if err != nil {
		return fmt.Errorf("wait confirm %s: %w", routingKey, err)
	}
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotConfirmed, routingKey)
	}
	return nil
}

func (p *Publisher) Close() error { return p.ch.Close() }

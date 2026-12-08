// Package consumer is the RabbitMQ transport for the notification service:
// it declares the queues, pulls messages and decides ack / retry / dead-letter.
package consumer

import (
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/swathikrish753/ecommerce/pkg/events"
)

// Queue names. Each consumer owns its queues; the producer only knows the exchange.
const (
	QueueUserRegistered = "notification.user_registered"
	QueueRetry          = QueueUserRegistered + ".retry"
	QueueDLQ            = QueueUserRegistered + ".dlq"
	ExchangeDLX         = "ecom.dlx"
)

// DeclareTopology creates (idempotently) everything this consumer needs:
//
//	ecom.events (topic) --user.registered--> notification.user_registered
//	                                              |            ^
//	        transient error: republish  ----------+            | TTL expires,
//	                                              v            | dead-lettered back
//	                               notification.user_registered.retry (no consumer)
//
//	poison / permanent / out of attempts: nack(requeue=false)
//	    --> ecom.dlx (direct) --> notification.user_registered.dlq (humans look here)
func DeclareTopology(ch *amqp.Channel, retryDelay time.Duration) error {
	if err := ch.ExchangeDeclare(events.Exchange, amqp.ExchangeTopic, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare %s: %w", events.Exchange, err)
	}
	if err := ch.ExchangeDeclare(ExchangeDLX, amqp.ExchangeDirect, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare %s: %w", ExchangeDLX, err)
	}

	// Main queue: rejected messages are dead-lettered to ecom.dlx with the queue name as key.
	if _, err := ch.QueueDeclare(QueueUserRegistered, true, false, false, false, amqp.Table{
		"x-queue-type":              "quorum", // replicated, the recommended type for durable work queues
		"x-dead-letter-exchange":    ExchangeDLX,
		"x-dead-letter-routing-key": QueueUserRegistered,
	}); err != nil {
		return fmt.Errorf("declare %s: %w", QueueUserRegistered, err)
	}
	if err := ch.QueueBind(QueueUserRegistered, events.RoutingUserRegistered, events.Exchange, false, nil); err != nil {
		return fmt.Errorf("bind %s: %w", QueueUserRegistered, err)
	}

	// Retry queue: nobody consumes it. Messages wait out the TTL, then RabbitMQ
	// dead-letters them via the default exchange straight back to the main queue.
	if _, err := ch.QueueDeclare(QueueRetry, true, false, false, false, amqp.Table{
		"x-message-ttl":             retryDelay.Milliseconds(),
		"x-dead-letter-exchange":    "",
		"x-dead-letter-routing-key": QueueUserRegistered,
	}); err != nil {
		return fmt.Errorf("declare %s: %w", QueueRetry, err)
	}

	// Dead-letter queue: the parking lot.
	if _, err := ch.QueueDeclare(QueueDLQ, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare %s: %w", QueueDLQ, err)
	}
	if err := ch.QueueBind(QueueDLQ, QueueUserRegistered, ExchangeDLX, false, nil); err != nil {
		return fmt.Errorf("bind %s: %w", QueueDLQ, err)
	}
	return nil
}

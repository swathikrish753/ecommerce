package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/sirupsen/logrus"

	"github.com/swathikrish753/ecommerce/pkg/events"
	"github.com/swathikrish753/ecommerce/pkg/rabbitmq"
	"github.com/swathikrish753/ecommerce/pkg/reqctx"
	"github.com/swathikrish753/ecommerce/services/notification/internal/domain"
)

// HeaderAttempt counts how many times a message has been tried.
const HeaderAttempt = "x-attempt"

// Handler is the business logic the consumer calls for each event.
type Handler interface {
	UserRegistered(ctx context.Context, evt events.UserRegistered) error
}

// Retrier republishes a message (we pass a confirm-mode publisher on the default exchange).
type Retrier interface {
	Publish(ctx context.Context, routingKey string, m rabbitmq.Message) error
}

type Config struct {
	Prefetch    int
	MaxAttempts int
}

type Consumer struct {
	ch      *amqp.Channel
	retrier Retrier
	handler Handler
	cfg     Config
	log     *logrus.Entry
}

func New(ch *amqp.Channel, retrier Retrier, h Handler, cfg Config, log *logrus.Entry) *Consumer {
	return &Consumer{ch: ch, retrier: retrier, handler: h, cfg: cfg, log: log}
}

// Run consumes until ctx is cancelled (clean shutdown, returns nil) or the
// channel dies (returns an error so main can exit and get restarted).
func (c *Consumer) Run(ctx context.Context) error {
	// Prefetch: the broker sends at most N unacked messages at a time. Without
	// it RabbitMQ pushes the whole backlog into this process's memory.
	if err := c.ch.Qos(c.cfg.Prefetch, 0, false); err != nil {
		return fmt.Errorf("qos: %w", err)
	}
	const tag = "notification"
	deliveries, err := c.ch.Consume(QueueUserRegistered, tag, false /* manual ack */, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume: %w", err)
	}

	for {
		select {
		case <-ctx.Done():
			// Stop new deliveries. Anything prefetched but unacked goes back to
			// the queue when the channel closes, so nothing is lost.
			_ = c.ch.Cancel(tag, false)
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return errors.New("delivery channel closed (connection or channel lost)")
			}
			c.handle(ctx, d)
		}
	}
}

// Action is what to do with a message after the handler ran.
type Action int

const (
	Ack        Action = iota // done
	Retry                    // transient failure, try again later
	DeadLetter               // give up: poison, permanent, or out of attempts
)

// Decide is the whole retry policy, as a pure function so it is easy to test.
// attempt is 1 for the first delivery.
func Decide(err error, attempt, maxAttempts int) Action {
	switch {
	case err == nil:
		return Ack
	case errors.Is(err, domain.ErrPermanent):
		return DeadLetter
	case attempt >= maxAttempts:
		return DeadLetter
	default:
		return Retry
	}
}

func (c *Consumer) handle(ctx context.Context, d amqp.Delivery) {
	attempt := attemptOf(d) + 1
	reqID, _ := d.Headers[events.HeaderRequestID].(string)
	log := c.log.WithFields(logrus.Fields{
		"message_id": d.MessageId, "routing_key": d.RoutingKey, "attempt": attempt, "request_id": reqID,
	})
	hctx := reqctx.WithRequestID(ctx, reqID)

	var evt events.UserRegistered
	err := json.Unmarshal(d.Body, &evt)
	if err != nil {
		err = fmt.Errorf("%w: decode body: %v", domain.ErrPermanent, err) // poison message
	} else {
		err = c.handler.UserRegistered(hctx, evt)
	}

	switch Decide(err, attempt, c.cfg.MaxAttempts) {
	case Ack:
		log.Debug("handled")
		c.ack(d, log)

	case DeadLetter:
		log.WithError(err).Warn("dead-lettering message")
		// requeue=false + the queue's x-dead-letter-exchange = goes to the DLQ.
		if nerr := d.Nack(false, false); nerr != nil {
			log.WithError(nerr).Error("nack failed")
		}

	case Retry:
		log.WithError(err).Info("transient failure, scheduling retry")
		headers := amqp.Table{}
		for k, v := range d.Headers {
			headers[k] = v
		}
		headers[HeaderAttempt] = int32(attempt)
		// Publish the copy first, ack the original second. If we crash in between
		// the message is delivered twice (dedup handles it), never zero times.
		perr := c.retrier.Publish(ctx, QueueRetry, rabbitmq.Message{
			ID: d.MessageId, Type: d.Type, Body: d.Body, Headers: headers,
		})
		if perr != nil {
			log.WithError(perr).Error("could not schedule retry, requeueing")
			_ = d.Nack(false, true)
			return
		}
		c.ack(d, log)
	}
}

func (c *Consumer) ack(d amqp.Delivery, log *logrus.Entry) {
	if err := d.Ack(false); err != nil {
		log.WithError(err).Error("ack failed")
	}
}

// attemptOf reads the x-attempt header. AMQP integer headers can arrive as
// several Go types depending on who wrote them, so accept all of them.
func attemptOf(d amqp.Delivery) int {
	switch v := d.Headers[HeaderAttempt].(type) {
	case int32:
		return int(v)
	case int64:
		return int(v)
	case int:
		return v
	default:
		return 0
	}
}

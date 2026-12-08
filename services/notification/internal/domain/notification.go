package domain

import (
	"context"
	"errors"
)

// Email is one outgoing message.
type Email struct {
	To      string
	Subject string
	Body    string
}

// EmailSender delivers an email (SMTP, SES, SendGrid... today: the log).
type EmailSender interface {
	Send(ctx context.Context, e Email) error
}

// ErrPermanent marks a failure that will never succeed on retry (bad address,
// malformed event). The consumer sends these straight to the dead-letter queue
// instead of burning retries. Wrap it: fmt.Errorf("%w: ...", ErrPermanent).
var ErrPermanent = errors.New("permanent failure")

// Deduper remembers which events were already handled. RabbitMQ delivers
// at-least-once, so the same event can arrive twice.
type Deduper interface {
	Seen(eventID string) bool
	Mark(eventID string)
}

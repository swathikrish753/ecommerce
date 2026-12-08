// Package events adapts the auth service's domain events onto RabbitMQ.
package events

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/swathikrish753/ecommerce/pkg/events"
	"github.com/swathikrish753/ecommerce/pkg/rabbitmq"
	"github.com/swathikrish753/ecommerce/pkg/reqctx"
	"github.com/swathikrish753/ecommerce/services/auth/internal/domain"
)

// RabbitPublisher implements domain.EventPublisher.
type RabbitPublisher struct {
	pub *rabbitmq.Publisher
}

func NewRabbitPublisher(pub *rabbitmq.Publisher) *RabbitPublisher {
	return &RabbitPublisher{pub: pub}
}

func (p *RabbitPublisher) UserRegistered(ctx context.Context, u *domain.User) error {
	evt := events.UserRegistered{
		EventID:    uuid.NewString(),
		UserID:     u.ID,
		Email:      u.Email,
		OccurredAt: time.Now().UTC(),
	}
	body, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("encode user.registered: %w", err)
	}
	headers := amqp.Table{}
	if id := reqctx.RequestID(ctx); id != "" {
		headers[events.HeaderRequestID] = id
	}
	return p.pub.Publish(ctx, events.RoutingUserRegistered, rabbitmq.Message{
		ID:      evt.EventID,
		Type:    events.RoutingUserRegistered,
		Body:    body,
		Headers: headers,
	})
}

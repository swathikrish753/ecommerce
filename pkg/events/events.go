// Package events is the shared contract for asynchronous messages: exchange
// names, routing keys and payload shapes. Like the .proto files on Day 7, it is
// the one place producer and consumer agree on, so they never import each other.
package events

import "time"

const (
	// Exchange is the topic exchange every domain event is published to.
	Exchange = "ecom.events"

	// RoutingUserRegistered is published by auth after a user signs up.
	RoutingUserRegistered = "user.registered"

	// HeaderRequestID carries the originating HTTP request id across the broker,
	// so one request can be followed through every service's logs.
	HeaderRequestID = "x-request-id"
)

// UserRegistered is the JSON body of a user.registered message.
// EventID is unique per event, so a consumer can spot a redelivered duplicate.
type UserRegistered struct {
	EventID    string    `json:"event_id"`
	UserID     string    `json:"user_id"`
	Email      string    `json:"email"`
	OccurredAt time.Time `json:"occurred_at"`
}

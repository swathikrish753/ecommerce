package service

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/swathikrish753/ecommerce/pkg/events"
	"github.com/swathikrish753/ecommerce/services/notification/internal/domain"
)

// Notifier turns domain events into emails. It knows nothing about RabbitMQ.
type Notifier struct {
	sender domain.EmailSender
	dedup  domain.Deduper
}

func NewNotifier(sender domain.EmailSender, dedup domain.Deduper) *Notifier {
	return &Notifier{sender: sender, dedup: dedup}
}

// UserRegistered sends the welcome email. Returning nil means "done, ack it".
func (n *Notifier) UserRegistered(ctx context.Context, evt events.UserRegistered) error {
	if evt.EventID == "" || !strings.Contains(evt.Email, "@") {
		return fmt.Errorf("%w: invalid user.registered event %+v", domain.ErrPermanent, evt)
	}
	// Idempotent consumer: a redelivery after a crash between "send" and "ack"
	// must not email the user twice.
	if n.dedup.Seen(evt.EventID) {
		return nil
	}
	err := n.sender.Send(ctx, domain.Email{
		To:      evt.Email,
		Subject: "Welcome to the store!",
		Body:    "Thanks for signing up. Happy shopping.",
	})
	if err != nil {
		return err
	}
	n.dedup.Mark(evt.EventID) // only after success, or a failed send would be skipped on retry
	return nil
}

// MemoryDeduper remembers the last `capacity` event ids in this process.
// Good enough for one replica; with several replicas, or across restarts, the
// "seen" set must live in a shared store (Redis SETNX or a DB unique key, Day 9).
type MemoryDeduper struct {
	mu       sync.Mutex
	capacity int
	seen     map[string]struct{}
	order    []string // FIFO eviction so memory stays bounded
}

func NewMemoryDeduper(capacity int) *MemoryDeduper {
	return &MemoryDeduper{capacity: capacity, seen: make(map[string]struct{}, capacity)}
}

func (d *MemoryDeduper) Seen(id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, ok := d.seen[id]
	return ok
}

func (d *MemoryDeduper) Mark(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.seen[id]; ok {
		return
	}
	if len(d.order) >= d.capacity {
		oldest := d.order[0]
		d.order = d.order[1:]
		delete(d.seen, oldest)
	}
	d.seen[id] = struct{}{}
	d.order = append(d.order, id)
}

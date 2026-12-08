package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/swathikrish753/ecommerce/pkg/events"
	"github.com/swathikrish753/ecommerce/services/notification/internal/domain"
	"github.com/swathikrish753/ecommerce/services/notification/internal/service"
)

type fakeSender struct {
	sent []domain.Email
	err  error
}

func (f *fakeSender) Send(_ context.Context, e domain.Email) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, e)
	return nil
}

func evt(id, email string) events.UserRegistered {
	return events.UserRegistered{EventID: id, UserID: "u-1", Email: email}
}

func TestUserRegistered_SendsWelcomeEmail(t *testing.T) {
	s := &fakeSender{}
	n := service.NewNotifier(s, service.NewMemoryDeduper(10))
	if err := n.UserRegistered(context.Background(), evt("e1", "a@x.com")); err != nil {
		t.Fatal(err)
	}
	if len(s.sent) != 1 || s.sent[0].To != "a@x.com" {
		t.Fatalf("sent %+v", s.sent)
	}
}

func TestUserRegistered_DuplicateIsSkipped(t *testing.T) {
	s := &fakeSender{}
	n := service.NewNotifier(s, service.NewMemoryDeduper(10))
	ctx := context.Background()
	_ = n.UserRegistered(ctx, evt("e1", "a@x.com"))
	_ = n.UserRegistered(ctx, evt("e1", "a@x.com")) // redelivery
	if len(s.sent) != 1 {
		t.Fatalf("want 1 email, got %d", len(s.sent))
	}
}

func TestUserRegistered_FailedSendIsNotMarkedSeen(t *testing.T) {
	s := &fakeSender{err: errors.New("smtp down")}
	n := service.NewNotifier(s, service.NewMemoryDeduper(10))
	ctx := context.Background()
	if err := n.UserRegistered(ctx, evt("e1", "a@x.com")); err == nil {
		t.Fatal("want error")
	}
	s.err = nil
	if err := n.UserRegistered(ctx, evt("e1", "a@x.com")); err != nil {
		t.Fatal(err)
	}
	if len(s.sent) != 1 {
		t.Fatalf("retry after failure must send, got %d", len(s.sent))
	}
}

func TestUserRegistered_InvalidEventIsPermanent(t *testing.T) {
	n := service.NewNotifier(&fakeSender{}, service.NewMemoryDeduper(10))
	for name, e := range map[string]events.UserRegistered{
		"no id":    evt("", "a@x.com"),
		"no email": evt("e1", ""),
		"bad mail": evt("e1", "not-an-email"),
	} {
		if err := n.UserRegistered(context.Background(), e); !errors.Is(err, domain.ErrPermanent) {
			t.Errorf("%s: want ErrPermanent, got %v", name, err)
		}
	}
}

func TestMemoryDeduper_EvictsOldest(t *testing.T) {
	d := service.NewMemoryDeduper(2)
	d.Mark("a")
	d.Mark("b")
	d.Mark("c") // evicts a
	if d.Seen("a") || !d.Seen("b") || !d.Seen("c") {
		t.Fatalf("eviction wrong: a=%v b=%v c=%v", d.Seen("a"), d.Seen("b"), d.Seen("c"))
	}
}

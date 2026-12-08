package consumer_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/swathikrish753/ecommerce/services/notification/internal/consumer"
	"github.com/swathikrish753/ecommerce/services/notification/internal/domain"
)

func TestDecide(t *testing.T) {
	transient := errors.New("smtp timeout")
	permanent := fmt.Errorf("%w: bad address", domain.ErrPermanent)

	cases := []struct {
		name    string
		err     error
		attempt int
		want    consumer.Action
	}{
		{"success", nil, 1, consumer.Ack},
		{"success on last try", nil, 5, consumer.Ack},
		{"transient first try", transient, 1, consumer.Retry},
		{"transient before last", transient, 4, consumer.Retry},
		{"transient out of attempts", transient, 5, consumer.DeadLetter},
		{"permanent never retried", permanent, 1, consumer.DeadLetter},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := consumer.Decide(tc.err, tc.attempt, 5); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

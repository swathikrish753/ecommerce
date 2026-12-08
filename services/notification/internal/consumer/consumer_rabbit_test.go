package consumer_test

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/sirupsen/logrus"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/swathikrish753/ecommerce/pkg/events"
	"github.com/swathikrish753/ecommerce/pkg/rabbitmq"
	"github.com/swathikrish753/ecommerce/services/notification/internal/consumer"
	"github.com/swathikrish753/ecommerce/services/notification/internal/domain"
	"github.com/swathikrish753/ecommerce/services/notification/internal/service"
)

// amqpURL starts a throwaway RabbitMQ with testcontainers, or uses
// ECOM_TEST_AMQP_URL if set (handy where Docker isn't available).
func amqpURL(t *testing.T) string {
	t.Helper()
	if u := os.Getenv("ECOM_TEST_AMQP_URL"); u != "" {
		return u
	}
	ctx := context.Background()
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "rabbitmq:4-alpine",
			ExposedPorts: []string{"5672/tcp"},
			WaitingFor:   wait.ForLog("Server startup complete").WithStartupTimeout(90 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		t.Fatalf("start rabbitmq: %v", err)
	}
	t.Cleanup(func() { _ = c.Terminate(ctx) })
	host, _ := c.Host(ctx)
	port, _ := c.MappedPort(ctx, "5672")
	return "amqp://guest:guest@" + host + ":" + port.Port() + "/"
}

// recordingSender counts sends per address so we can see retries happen.
type recordingSender struct {
	mu    sync.Mutex
	calls map[string]int
	inner domain.EmailSender
}

func (r *recordingSender) Send(ctx context.Context, e domain.Email) error {
	r.mu.Lock()
	r.calls[e.To]++
	r.mu.Unlock()
	return r.inner.Send(ctx, e)
}

func (r *recordingSender) count(to string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[to]
}

type stubSender struct{}

func (stubSender) Send(_ context.Context, e domain.Email) error {
	switch e.To {
	case "x@fail.test":
		return context.DeadlineExceeded // any non-permanent error
	case "x@bounce.test":
		return domain.ErrPermanent
	}
	return nil
}

func TestConsumer_AckRetryDeadLetter(t *testing.T) {
	url := amqpURL(t)
	conn, err := rabbitmq.Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	// Start from empty queues so reruns against a shared broker are deterministic.
	for _, q := range []string{consumer.QueueUserRegistered, consumer.QueueRetry, consumer.QueueDLQ} {
		_, _ = ch.QueueDelete(q, false, false, false)
	}
	ch.Close()
	ch, _ = conn.Channel()

	if err := consumer.DeclareTopology(ch, 200*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	retrier, err := rabbitmq.NewPublisher(conn, "")
	if err != nil {
		t.Fatal(err)
	}
	pub, err := rabbitmq.NewPublisher(conn, events.Exchange)
	if err != nil {
		t.Fatal(err)
	}

	rec := &recordingSender{calls: map[string]int{}, inner: stubSender{}}
	notifier := service.NewNotifier(rec, service.NewMemoryDeduper(100))
	log := logrus.NewEntry(logrus.New())
	c := consumer.New(ch, retrier, notifier, consumer.Config{Prefetch: 5, MaxAttempts: 3}, log)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	publish := func(id, email string) {
		body, _ := json.Marshal(events.UserRegistered{EventID: id, UserID: "u", Email: email})
		if err := pub.Publish(context.Background(), events.RoutingUserRegistered, rabbitmq.Message{ID: id, Body: body}); err != nil {
			t.Fatalf("publish: %v", err)
		}
	}
	publish("ok-1", "a@ok.test")
	publish("ok-1", "a@ok.test") // duplicate delivery of the same event
	publish("fail-1", "x@fail.test")
	publish("bounce-1", "x@bounce.test")
	// Poison: not JSON at all.
	if err := pub.Publish(context.Background(), events.RoutingUserRegistered, rabbitmq.Message{ID: "poison", Body: []byte("{not json")}); err != nil {
		t.Fatal(err)
	}

	// fail-1 (3 attempts), bounce-1 and poison must all end in the DLQ.
	inspect, _ := conn.Channel()
	defer inspect.Close()
	deadline := time.Now().Add(10 * time.Second)
	for {
		q, err := inspect.QueueDeclarePassive(consumer.QueueDLQ, true, false, false, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		if q.Messages == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("DLQ has %d messages, want 3", q.Messages)
		}
		time.Sleep(100 * time.Millisecond)
	}

	if got := rec.count("a@ok.test"); got != 1 {
		t.Errorf("duplicate event sent %d emails, want 1", got)
	}
	if got := rec.count("x@fail.test"); got != 3 {
		t.Errorf("transient failure tried %d times, want 3 (MaxAttempts)", got)
	}
	if got := rec.count("x@bounce.test"); got != 1 {
		t.Errorf("permanent failure tried %d times, want 1", got)
	}

	// The dead-lettered retry copy carries how many attempts it had.
	msgs := map[string]amqp.Delivery{}
	for i := 0; i < 3; i++ {
		d, ok, err := inspect.Get(consumer.QueueDLQ, true)
		if err != nil || !ok {
			t.Fatalf("get dlq: ok=%v err=%v", ok, err)
		}
		msgs[d.MessageId] = d
	}
	if a, _ := msgs["fail-1"].Headers[consumer.HeaderAttempt].(int32); a != 2 {
		t.Errorf("fail-1 x-attempt header = %v, want 2 (third try was the final one)", msgs["fail-1"].Headers[consumer.HeaderAttempt])
	}
	for _, id := range []string{"bounce-1", "poison"} {
		if _, ok := msgs[id]; !ok {
			t.Errorf("%s not in DLQ", id)
		}
	}
}

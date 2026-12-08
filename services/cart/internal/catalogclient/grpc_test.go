package catalogclient_test

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	catalogv1 "github.com/swathikrish753/ecommerce/gen/go/catalog/v1"
	"github.com/swathikrish753/ecommerce/pkg/grpcx"
	"github.com/swathikrish753/ecommerce/pkg/reqctx"
	"github.com/swathikrish753/ecommerce/services/cart/internal/catalogclient"
	"github.com/swathikrish753/ecommerce/services/cart/internal/domain"
)

// fakeCatalog stands in for the real catalog service. It records what arrived
// in the server-side context so we can prove the values crossed the wire.
type fakeCatalog struct {
	catalogv1.UnimplementedCatalogServiceServer
	delay        time.Duration
	gotRequestID string
	gotUserID    string
	gotDeadline  bool
}

func (f *fakeCatalog) GetProductBySKU(ctx context.Context, req *catalogv1.GetProductBySKURequest) (*catalogv1.GetProductBySKUResponse, error) {
	f.gotRequestID = reqctx.RequestID(ctx)
	f.gotUserID = reqctx.UserID(ctx)
	_, f.gotDeadline = ctx.Deadline()

	select {
	case <-time.After(f.delay):
	case <-ctx.Done(): // the client gave up: stop working instead of wasting CPU
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	if req.GetSku() != "MUG-1" {
		return nil, status.Error(codes.NotFound, "product not found")
	}
	return &catalogv1.GetProductBySKUResponse{
		Product: &catalogv1.Product{Sku: "MUG-1", Name: "Mug", PriceCents: 1299},
	}, nil
}

func (f *fakeCatalog) BatchGetProducts(_ context.Context, req *catalogv1.BatchGetProductsRequest) (*catalogv1.BatchGetProductsResponse, error) {
	var out []*catalogv1.Product
	for _, s := range req.GetSkus() {
		if s == "MUG-1" {
			out = append(out, &catalogv1.Product{Sku: "MUG-1", Name: "Mug", PriceCents: 1299})
		}
	}
	return &catalogv1.BatchGetProductsResponse{Products: out}, nil
}

func setup(t *testing.T, fake *fakeCatalog, timeout time.Duration) *catalogclient.GRPC {
	t.Helper()
	log := logrus.New()
	log.SetOutput(io.Discard)

	srv := grpcx.NewServer(0, log.WithField("service", "catalog-fake"))
	catalogv1.RegisterCatalogServiceServer(srv.GRPC, fake)
	lis := bufconn.Listen(1 << 20)
	go srv.Serve(lis)
	t.Cleanup(func() { srv.GRPC.Stop() })

	conn, err := grpcx.Dial("passthrough:///bufnet", timeout,
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return catalogclient.New(conn)
}

func TestGetProduct_FoundAndNotFound(t *testing.T) {
	c := setup(t, &fakeCatalog{}, time.Second)
	ctx := context.Background()

	p, err := c.GetProduct(ctx, "MUG-1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if p.Name != "Mug" || p.PriceCents != 1299 {
		t.Fatalf("unexpected product: %+v", p)
	}

	if _, err := c.GetProduct(ctx, "NOPE"); !errors.Is(err, domain.ErrProductNotFound) {
		t.Fatalf("want ErrProductNotFound, got %v", err)
	}
}

func TestGetProduct_PropagatesRequestIDUserIDAndDeadline(t *testing.T) {
	fake := &fakeCatalog{}
	c := setup(t, fake, time.Second)

	ctx := reqctx.WithRequestID(context.Background(), "req-123")
	ctx = reqctx.WithUserID(ctx, "user-42")
	if _, err := c.GetProduct(ctx, "MUG-1"); err != nil {
		t.Fatalf("get: %v", err)
	}

	if fake.gotRequestID != "req-123" {
		t.Errorf("request id not propagated: got %q", fake.gotRequestID)
	}
	if fake.gotUserID != "user-42" {
		t.Errorf("user id not propagated: got %q", fake.gotUserID)
	}
	if !fake.gotDeadline {
		t.Error("server saw no deadline; the client default timeout was not applied")
	}
}

func TestGetProduct_SlowCatalogIsUnavailable(t *testing.T) {
	c := setup(t, &fakeCatalog{delay: 500 * time.Millisecond}, 50*time.Millisecond)

	start := time.Now()
	_, err := c.GetProduct(context.Background(), "MUG-1")
	if !errors.Is(err, domain.ErrCatalogUnavailable) {
		t.Fatalf("want ErrCatalogUnavailable, got %v", err)
	}
	if took := time.Since(start); took > 300*time.Millisecond {
		t.Fatalf("call took %v; the deadline did not cut it short", took)
	}
}

func TestGetProduct_CallerDeadlineWins(t *testing.T) {
	// Default timeout is generous, but the caller's own (shorter) budget must win.
	c := setup(t, &fakeCatalog{delay: 500 * time.Millisecond}, 5*time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.GetProduct(ctx, "MUG-1"); !errors.Is(err, domain.ErrCatalogUnavailable) {
		t.Fatalf("want ErrCatalogUnavailable, got %v", err)
	}
}

func TestGetProducts_Batch(t *testing.T) {
	c := setup(t, &fakeCatalog{}, time.Second)

	got, err := c.GetProducts(context.Background(), []string{"MUG-1", "NOPE"})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(got) != 1 || got["MUG-1"] == nil {
		t.Fatalf("want only MUG-1, got %v", got)
	}
}

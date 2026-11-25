package grpcserver_test

import (
	"context"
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
	"github.com/swathikrish753/ecommerce/services/catalog/internal/domain"
	"github.com/swathikrish753/ecommerce/services/catalog/internal/grpcserver"
	"github.com/swathikrish753/ecommerce/services/catalog/internal/service"
)

// fakeRepo is an in-memory domain.ProductRepository keyed by SKU.
type fakeRepo struct {
	bySKU     map[string]*domain.Product
	lastBatch []string
}

func (f *fakeRepo) Create(context.Context, *domain.Product) error { return nil }
func (f *fakeRepo) GetByID(context.Context, string) (*domain.Product, error) {
	return nil, domain.ErrProductNotFound
}
func (f *fakeRepo) List(context.Context, string, string, int64) ([]*domain.Product, error) {
	return nil, nil
}
func (f *fakeRepo) GetBySKU(_ context.Context, sku string) (*domain.Product, error) {
	if p, ok := f.bySKU[sku]; ok {
		return p, nil
	}
	return nil, domain.ErrProductNotFound
}
func (f *fakeRepo) GetBySKUs(_ context.Context, skus []string) ([]*domain.Product, error) {
	f.lastBatch = skus
	var out []*domain.Product
	for _, s := range skus {
		if p, ok := f.bySKU[s]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func newClient(t *testing.T, repo *fakeRepo) catalogv1.CatalogServiceClient {
	t.Helper()
	log := logrus.New()
	log.SetOutput(io.Discard)

	srv := grpcx.NewServer(0, log.WithField("service", "catalog-test"))
	catalogv1.RegisterCatalogServiceServer(srv.GRPC, grpcserver.New(service.NewCatalog(repo)))
	lis := bufconn.Listen(1 << 20)
	go srv.Serve(lis)
	t.Cleanup(func() { srv.GRPC.Stop() })

	conn, err := grpcx.Dial("passthrough:///bufnet", time.Second,
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return catalogv1.NewCatalogServiceClient(conn)
}

func TestGetProductBySKU(t *testing.T) {
	repo := &fakeRepo{bySKU: map[string]*domain.Product{
		"MUG-1": {ID: "abc", SKU: "MUG-1", Name: "Mug", PriceCents: 1299},
	}}
	c := newClient(t, repo)
	ctx := context.Background()

	resp, err := c.GetProductBySKU(ctx, &catalogv1.GetProductBySKURequest{Sku: "MUG-1"})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got := resp.GetProduct(); got.GetName() != "Mug" || got.GetPriceCents() != 1299 || got.GetId() != "abc" {
		t.Fatalf("unexpected product: %v", got)
	}

	tests := []struct {
		name string
		sku  string
		want codes.Code
	}{
		{"unknown sku is NotFound", "NOPE", codes.NotFound},
		{"empty sku is InvalidArgument", "", codes.InvalidArgument},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := c.GetProductBySKU(ctx, &catalogv1.GetProductBySKURequest{Sku: tc.sku})
			if code := status.Code(err); code != tc.want {
				t.Fatalf("want %v, got %v (%v)", tc.want, code, err)
			}
		})
	}
}

func TestBatchGetProducts_SkipsMissingAndDedupes(t *testing.T) {
	repo := &fakeRepo{bySKU: map[string]*domain.Product{
		"MUG-1": {SKU: "MUG-1", Name: "Mug", PriceCents: 1299},
		"PEN-1": {SKU: "PEN-1", Name: "Pen", PriceCents: 199},
	}}
	c := newClient(t, repo)

	resp, err := c.BatchGetProducts(context.Background(), &catalogv1.BatchGetProductsRequest{
		Skus: []string{"MUG-1", "PEN-1", "MUG-1", "", "NOPE"},
	})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if n := len(resp.GetProducts()); n != 2 {
		t.Fatalf("want 2 products, got %d", n)
	}
	if n := len(repo.lastBatch); n != 3 {
		t.Fatalf("want 3 unique non-empty skus sent to repo, got %d: %v", n, repo.lastBatch)
	}
}

func TestBatchGetProducts_TooMany(t *testing.T) {
	c := newClient(t, &fakeRepo{})
	skus := make([]string, 201)
	for i := range skus {
		skus[i] = "S"
	}
	_, err := c.BatchGetProducts(context.Background(), &catalogv1.BatchGetProductsRequest{Skus: skus})
	if code := status.Code(err); code != codes.InvalidArgument {
		t.Fatalf("want InvalidArgument, got %v", code)
	}
}

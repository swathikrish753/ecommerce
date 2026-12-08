// Package catalogclient is the cart's adapter to the catalog's gRPC API.
// It is the only cart package that imports generated protobuf code: it converts
// proto messages to domain.Product and gRPC status codes to domain errors.
package catalogclient

import (
	"context"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	catalogv1 "github.com/swathikrish753/ecommerce/gen/go/catalog/v1"
	"github.com/swathikrish753/ecommerce/services/cart/internal/domain"
)

type GRPC struct {
	client catalogv1.CatalogServiceClient
}

// New wraps an existing connection (built once in main via grpcx.Dial).
func New(conn grpc.ClientConnInterface) *GRPC {
	return &GRPC{client: catalogv1.NewCatalogServiceClient(conn)}
}

var _ domain.ProductCatalog = (*GRPC)(nil) // compile-time interface check

func (c *GRPC) GetProduct(ctx context.Context, sku string) (*domain.Product, error) {
	resp, err := c.client.GetProductBySKU(ctx, &catalogv1.GetProductBySKURequest{Sku: sku})
	if err != nil {
		return nil, mapErr(err)
	}
	return fromProto(resp.GetProduct()), nil
}

func (c *GRPC) GetProducts(ctx context.Context, skus []string) (map[string]*domain.Product, error) {
	resp, err := c.client.BatchGetProducts(ctx, &catalogv1.BatchGetProductsRequest{Skus: skus})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make(map[string]*domain.Product, len(resp.GetProducts()))
	for _, p := range resp.GetProducts() {
		out[p.GetSku()] = fromProto(p)
	}
	return out, nil
}

// mapErr turns a gRPC status into a domain error. NotFound is a real answer
// ("that SKU does not exist"); Unavailable / DeadlineExceeded mean "no answer",
// which the service treats very differently.
func mapErr(err error) error {
	switch status.Code(err) {
	case codes.NotFound:
		return domain.ErrProductNotFound
	case codes.Unavailable, codes.DeadlineExceeded:
		return fmt.Errorf("%w: %v", domain.ErrCatalogUnavailable, err)
	default:
		return fmt.Errorf("catalog call: %w", err)
	}
}

func fromProto(p *catalogv1.Product) *domain.Product {
	return &domain.Product{SKU: p.GetSku(), Name: p.GetName(), PriceCents: p.GetPriceCents()}
}

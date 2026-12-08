// Package grpcserver is the catalog's gRPC transport. It sits at the same layer as
// handler/ (HTTP): both are thin adapters over the same service.Catalog, so the
// business logic is written once and exposed twice.
package grpcserver

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	catalogv1 "github.com/swathikrish753/ecommerce/gen/go/catalog/v1"
	"github.com/swathikrish753/ecommerce/services/catalog/internal/domain"
	"github.com/swathikrish753/ecommerce/services/catalog/internal/service"
)

type CatalogServer struct {
	// Embedding the Unimplemented server keeps us compiling when the .proto gains
	// a new RPC: the new method answers codes.Unimplemented until we write it.
	catalogv1.UnimplementedCatalogServiceServer
	svc *service.Catalog
}

func New(svc *service.Catalog) *CatalogServer {
	return &CatalogServer{svc: svc}
}

func (s *CatalogServer) GetProductBySKU(ctx context.Context, req *catalogv1.GetProductBySKURequest) (*catalogv1.GetProductBySKUResponse, error) {
	p, err := s.svc.GetBySKU(ctx, req.GetSku())
	if err != nil {
		return nil, toStatus(err)
	}
	return &catalogv1.GetProductBySKUResponse{Product: toProto(p)}, nil
}

func (s *CatalogServer) BatchGetProducts(ctx context.Context, req *catalogv1.BatchGetProductsRequest) (*catalogv1.BatchGetProductsResponse, error) {
	ps, err := s.svc.GetBySKUs(ctx, req.GetSkus())
	if err != nil {
		return nil, toStatus(err)
	}
	out := make([]*catalogv1.Product, 0, len(ps))
	for _, p := range ps {
		out = append(out, toProto(p))
	}
	return &catalogv1.BatchGetProductsResponse{Products: out}, nil
}

// toStatus is the gRPC twin of the HTTP handler's mapErr: domain errors become
// status codes, and anything unexpected becomes Internal without leaking details.
func toStatus(err error) error {
	switch {
	case errors.Is(err, domain.ErrProductNotFound):
		return status.Error(codes.NotFound, "product not found")
	case errors.Is(err, service.ErrInvalidProduct):
		return status.Error(codes.InvalidArgument, "sku required; at most 200 skus per batch")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	default:
		return status.Error(codes.Internal, "catalog error")
	}
}

func toProto(p *domain.Product) *catalogv1.Product {
	return &catalogv1.Product{
		Id:         p.ID,
		Sku:        p.SKU,
		Name:       p.Name,
		Category:   p.Category,
		PriceCents: p.PriceCents,
	}
}

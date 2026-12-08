package domain

import (
	"context"
	"errors"
)

// CartItem is one line in a user's cart: a SKU and how many of it.
// Redis stores only sku -> quantity. Name and prices are filled in from the
// catalog when the cart is read (Day 7), so a price change shows up immediately.
type CartItem struct {
	SKU            string `json:"sku"`
	Quantity       int64  `json:"quantity"`
	Name           string `json:"name,omitempty"`
	UnitPriceCents int64  `json:"unit_price_cents,omitempty"`
	LineTotalCents int64  `json:"line_total_cents,omitempty"`
}

// Cart is the full cart for one user.
type Cart struct {
	UserID     string      `json:"user_id"`
	Items      []*CartItem `json:"items"`
	TotalCents int64       `json:"total_cents"`
	// Priced is false when the catalog could not be reached: the cart still
	// loads (graceful degradation), just without names and prices.
	Priced bool `json:"priced"`
}

// Product is the cart's own view of a catalog product: only the fields the cart
// needs. The cart never imports the catalog's types or the generated protobuf code
// outside its adapter, so a catalog change can't ripple through the cart's logic.
type Product struct {
	SKU        string
	Name       string
	PriceCents int64
}

var (
	ErrItemNotFound = errors.New("item not in cart")
	// ErrProductNotFound means the catalog answered and the SKU does not exist.
	ErrProductNotFound = errors.New("product does not exist")
	// ErrCatalogUnavailable means we could not get an answer (down, timeout).
	ErrCatalogUnavailable = errors.New("catalog unavailable")
)

// ProductCatalog is what the cart needs from the catalog service. The gRPC client
// in catalogclient/ implements it; tests use a fake.
type ProductCatalog interface {
	GetProduct(ctx context.Context, sku string) (*Product, error)
	// GetProducts returns found products keyed by SKU; missing SKUs are absent.
	GetProducts(ctx context.Context, skus []string) (map[string]*Product, error)
}

type CartRepository interface {
	Get(ctx context.Context, userID string) (*Cart, error)
	// AddItem atomically increments the quantity of sku by delta and returns the new quantity.
	AddItem(ctx context.Context, userID, sku string, delta int64) (int64, error)
	// SetQuantity overwrites the quantity of an existing sku.
	SetQuantity(ctx context.Context, userID, sku string, qty int64) error
	RemoveItem(ctx context.Context, userID, sku string) error
	Clear(ctx context.Context, userID string) error
}

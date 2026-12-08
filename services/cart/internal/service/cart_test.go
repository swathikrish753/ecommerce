package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/swathikrish753/ecommerce/services/cart/internal/domain"
	"github.com/swathikrish753/ecommerce/services/cart/internal/service"
)

// memRepo is an in-memory CartRepository: enough to test service logic without Redis.
type memRepo struct {
	carts    map[string]map[string]int64
	addCalls int
}

func newMemRepo() *memRepo { return &memRepo{carts: map[string]map[string]int64{}} }

func (m *memRepo) Get(_ context.Context, userID string) (*domain.Cart, error) {
	c := &domain.Cart{UserID: userID, Items: []*domain.CartItem{}}
	for sku, q := range m.carts[userID] {
		c.Items = append(c.Items, &domain.CartItem{SKU: sku, Quantity: q})
	}
	return c, nil
}
func (m *memRepo) AddItem(_ context.Context, userID, sku string, delta int64) (int64, error) {
	m.addCalls++
	if m.carts[userID] == nil {
		m.carts[userID] = map[string]int64{}
	}
	m.carts[userID][sku] += delta
	return m.carts[userID][sku], nil
}
func (m *memRepo) SetQuantity(_ context.Context, userID, sku string, qty int64) error {
	m.carts[userID][sku] = qty
	return nil
}
func (m *memRepo) RemoveItem(_ context.Context, userID, sku string) error {
	delete(m.carts[userID], sku)
	return nil
}
func (m *memRepo) Clear(_ context.Context, userID string) error {
	delete(m.carts, userID)
	return nil
}

// fakeCatalog implements domain.ProductCatalog. down simulates an outage.
type fakeCatalog struct {
	products map[string]*domain.Product
	down     bool
}

func (f *fakeCatalog) GetProduct(_ context.Context, sku string) (*domain.Product, error) {
	if f.down {
		return nil, domain.ErrCatalogUnavailable
	}
	if p, ok := f.products[sku]; ok {
		return p, nil
	}
	return nil, domain.ErrProductNotFound
}
func (f *fakeCatalog) GetProducts(_ context.Context, skus []string) (map[string]*domain.Product, error) {
	if f.down {
		return nil, domain.ErrCatalogUnavailable
	}
	out := map[string]*domain.Product{}
	for _, s := range skus {
		if p, ok := f.products[s]; ok {
			out[s] = p
		}
	}
	return out, nil
}

func newCatalog() *fakeCatalog {
	return &fakeCatalog{products: map[string]*domain.Product{
		"MUG-1": {SKU: "MUG-1", Name: "Mug", PriceCents: 1299},
		"PEN-1": {SKU: "PEN-1", Name: "Pen", PriceCents: 199},
	}}
}

func TestAddItem_ValidatesAgainstCatalog(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name      string
		sku       string
		down      bool
		wantErr   error
		wantWrite bool
	}{
		{"known sku is added", "MUG-1", false, nil, true},
		{"unknown sku is rejected", "NOPE", false, domain.ErrProductNotFound, false},
		{"catalog down fails closed", "MUG-1", true, domain.ErrCatalogUnavailable, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, cat := newMemRepo(), newCatalog()
			cat.down = tc.down
			svc := service.NewCart(repo, cat)

			_, err := svc.AddItem(ctx, "u1", tc.sku, 2)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("want %v, got %v", tc.wantErr, err)
			}
			if wrote := repo.addCalls > 0; wrote != tc.wantWrite {
				t.Fatalf("repo written = %v, want %v", wrote, tc.wantWrite)
			}
		})
	}
}

func TestGet_PricesCartFromCatalog(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	svc := service.NewCart(repo, newCatalog())

	if _, err := svc.AddItem(ctx, "u1", "MUG-1", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddItem(ctx, "u1", "PEN-1", 3); err != nil {
		t.Fatal(err)
	}

	cart, err := svc.Get(ctx, "u1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !cart.Priced {
		t.Fatal("want priced cart")
	}
	if want := int64(2*1299 + 3*199); cart.TotalCents != want {
		t.Fatalf("total = %d, want %d", cart.TotalCents, want)
	}
}

func TestGet_DegradesWhenCatalogDown(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	cat := newCatalog()
	svc := service.NewCart(repo, cat)
	if _, err := svc.AddItem(ctx, "u1", "MUG-1", 1); err != nil {
		t.Fatal(err)
	}

	cat.down = true
	cart, err := svc.Get(ctx, "u1")
	if err != nil {
		t.Fatalf("reading a cart must not fail when catalog is down: %v", err)
	}
	if cart.Priced || len(cart.Items) != 1 || cart.TotalCents != 0 {
		t.Fatalf("want 1 unpriced item, got %+v", cart)
	}
}

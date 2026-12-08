package service

import (
	"context"
	"errors"

	"github.com/swathikrish753/ecommerce/services/cart/internal/domain"
)

var (
	ErrInvalidItem = errors.New("invalid cart item")
	ErrNoUser      = errors.New("missing user id")
)

// maxQuantity caps a single line so a typo can't put 10^9 items in a cart.
const maxQuantity = 99

type Cart struct {
	repo    domain.CartRepository
	catalog domain.ProductCatalog
}

func NewCart(repo domain.CartRepository, catalog domain.ProductCatalog) *Cart {
	return &Cart{repo: repo, catalog: catalog}
}

// Get loads the cart from Redis and prices it with ONE batch call to the catalog.
// If the catalog is down the cart still loads, unpriced: reading your cart should
// not fail just because a dependency is slow (graceful degradation).
func (s *Cart) Get(ctx context.Context, userID string) (*domain.Cart, error) {
	if userID == "" {
		return nil, ErrNoUser
	}
	cart, err := s.repo.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(cart.Items) == 0 {
		cart.Priced = true
		return cart, nil
	}

	skus := make([]string, 0, len(cart.Items))
	for _, it := range cart.Items {
		skus = append(skus, it.SKU)
	}
	products, err := s.catalog.GetProducts(ctx, skus)
	if err != nil {
		return cart, nil // Priced stays false
	}

	for _, it := range cart.Items {
		p, ok := products[it.SKU]
		if !ok {
			continue // product was deleted from the catalog after it was added
		}
		it.Name = p.Name
		it.UnitPriceCents = p.PriceCents
		it.LineTotalCents = p.PriceCents * it.Quantity
		cart.TotalCents += it.LineTotalCents
	}
	cart.Priced = true
	return cart, nil
}

// AddItem adds qty of sku. If the line would exceed maxQuantity the increment is rolled back.
func (s *Cart) AddItem(ctx context.Context, userID, sku string, qty int64) (int64, error) {
	if userID == "" {
		return 0, ErrNoUser
	}
	if sku == "" || qty <= 0 || qty > maxQuantity {
		return 0, ErrInvalidItem
	}
	// Day 7: only real products go in a cart. Unlike Get, this fails closed: if the
	// catalog can't answer we return ErrCatalogUnavailable rather than guess.
	if _, err := s.catalog.GetProduct(ctx, sku); err != nil {
		return 0, err
	}
	n, err := s.repo.AddItem(ctx, userID, sku, qty)
	if err != nil {
		return 0, err
	}
	if n > maxQuantity {
		if _, rbErr := s.repo.AddItem(ctx, userID, sku, -qty); rbErr != nil {
			return 0, rbErr
		}
		return 0, ErrInvalidItem
	}
	return n, nil
}

func (s *Cart) SetQuantity(ctx context.Context, userID, sku string, qty int64) error {
	if userID == "" {
		return ErrNoUser
	}
	if sku == "" || qty < 0 || qty > maxQuantity {
		return ErrInvalidItem
	}
	if qty == 0 {
		return s.repo.RemoveItem(ctx, userID, sku)
	}
	return s.repo.SetQuantity(ctx, userID, sku, qty)
}

func (s *Cart) RemoveItem(ctx context.Context, userID, sku string) error {
	if userID == "" {
		return ErrNoUser
	}
	if sku == "" {
		return ErrInvalidItem
	}
	return s.repo.RemoveItem(ctx, userID, sku)
}

func (s *Cart) Clear(ctx context.Context, userID string) error {
	if userID == "" {
		return ErrNoUser
	}
	return s.repo.Clear(ctx, userID)
}

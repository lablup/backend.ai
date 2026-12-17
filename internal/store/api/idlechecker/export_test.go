package idlecheckerstore

import (
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[idlechecker.OrderField]) {
	return s.spec, s.orders
}

// BindingSpecOf exposes the search Spec and the order map of the bindings to the tests.
func BindingSpecOf(s *Store) (*search.Spec, search.OrderMap[idlechecker.BindingOrderField]) {
	return s.bindingSpec, s.bindingOrders
}

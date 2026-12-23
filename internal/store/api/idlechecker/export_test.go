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

// NewFilters and NewBindingFilters build the filter declarations, which need no database.
func NewFilters() search.FilterSpec[idlechecker.Filter] { return newFilters() }

func NewBindingFilters() search.FilterSpec[idlechecker.BindingFilter] { return newBindingFilters() }

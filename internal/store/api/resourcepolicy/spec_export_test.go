package resourcepolicystore

import (
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[resourcepolicy.OrderField]) {
	return s.spec, s.orders
}

// NewFilters builds the filter declaration of a search that limits no relation, which needs no
// database.
func NewFilters() search.FilterSpec[resourcepolicy.Filter] { return newFilters(nil) }

package resourcepresetstore

import (
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[resourcepreset.OrderField]) {
	return s.spec, s.orders
}

// NewFilters builds the filter declaration, which needs no database.
func NewFilters() search.FilterSpec[resourcepreset.Filter] { return newFilters() }

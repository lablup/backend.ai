package recipestore

import (
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[recipe.OrderField]) { return s.spec, s.orders }

// NewFilters exposes the filter declaration to the tests.
func NewFilters() search.FilterSpec[recipe.Filter] { return newFilters() }

// RevisionSpecOf exposes the search Spec and the order map of the revision search.
func RevisionSpecOf(s *Store) (*search.Spec, search.OrderMap[recipe.RevisionOrderField]) {
	return s.revisionSpec, s.revisionOrders
}

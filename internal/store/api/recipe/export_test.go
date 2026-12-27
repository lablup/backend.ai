package recipestore

import (
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf returns the search spec of the revisions of s and its order map.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[recipe.RevisionOrderField]) {
	return s.revisionSpec, s.revisionOrders
}

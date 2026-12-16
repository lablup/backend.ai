package artifactregistrystore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the orders by name
// and type: no index serves them.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[artifactregistry.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, artifactregistry.OrderType)
	return s.spec, m
}

package artifactrevisionstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the orders by
// version and size: no index serves them.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[artifactrevision.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, artifactrevision.OrderVersion)
	delete(m, artifactrevision.OrderSizeBytes)
	return s.spec, m
}

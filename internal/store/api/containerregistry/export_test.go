package registrystore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the order by url:
// no index serves it. Remove the exclusion when a migration adds the index
// `container_registries(url, id)`.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[containerregistry.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, containerregistry.OrderURL)
	return s.spec, m
}

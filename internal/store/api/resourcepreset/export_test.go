package resourcepresetstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the order by name: no
// index serves it. Remove the exclusion when a migration adds the index
// `resource_presets(name, id)`.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[resourcepreset.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, resourcepreset.OrderName)
	return s.spec, m
}

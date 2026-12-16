package networkstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the order by name:
// no index serves it. Remove the exclusion when a migration adds the index
// `networks(name, id)` and `networks(name DESC, id DESC)`.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[network.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, network.OrderName)
	return s.spec, m
}

// RowsOf exposes the rows the standard operations see.
func RowsOf(s *Store) any { return s.rows }

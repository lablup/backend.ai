package sessionprofilestore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the order by
// created_at: no index serves it. Remove the exclusion when a migration adds the index.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[sessionprofile.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, sessionprofile.OrderCreatedAt)
	return s.spec, m
}

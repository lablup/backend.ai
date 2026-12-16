package storagevolumestore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/storagevolume"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the order by
// deleted_at: its index has no id column. Remove the exclusion when a migration adds the
// index `storage_volumes(deleted_at, id)`.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[storagevolume.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, storagevolume.OrderDeletedAt)
	return s.spec, m
}

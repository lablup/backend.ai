package vfolderstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the order by
// deleted_at: `ix_vfolders_deleted_at` serves the ascending order only, not the descending
// one with NULLS LAST. Remove the exclusion when a migration adds the index
// `vfolders(deleted_at DESC NULLS LAST, id DESC)`.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[vfolder.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, vfolder.OrderDeletedAt)
	return s.spec, m
}

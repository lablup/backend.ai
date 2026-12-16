package kernelstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/kernel"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the orders by
// terminated_at, state_changed_at and cluster_idx: kernels has no index for them that serves a
// search over the whole table. Remove the exclusions when a migration adds the indexes
// `kernels(terminated_at DESC NULLS LAST, id DESC)`, `kernels(state_changed_at, id)` and
// `kernels(cluster_idx, id)`.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[kernel.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, kernel.OrderTerminatedAt)
	delete(m, kernel.OrderStateChangedAt)
	delete(m, kernel.OrderClusterIdx)
	return s.spec, m
}

package resourceallocationstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the orders by slot
// name, requested and used: resource_allocations has an index on created_at alone. Remove the
// exclusions when a migration adds the indexes `resource_allocations(requested, id)` and
// `resource_allocations(used, id)`, and when the slot name order is served by a join that
// the index check accepts.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[resourceallocation.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, resourceallocation.OrderSlotName)
	delete(m, resourceallocation.OrderRequested)
	delete(m, resourceallocation.OrderUsed)
	return s.spec, m
}

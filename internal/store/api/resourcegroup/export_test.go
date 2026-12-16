package resourcegroupstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[resourcegroup.OrderField]) {
	return s.spec, s.orders
}

// SessionSpecOf exposes the search Spec and the order map of the sessions list to the tests,
// without the orders no index of sessions serves: tier, priority, state and
// requested_starts_at. A list under a resource group needs the index
// `sessions(resource_group_id, created_at, id)` for its default order; add the orders when a
// migration adds the indexes.
func SessionSpecOf(s *Store) (*search.Spec, search.OrderMap[session.OrderField]) {
	m := maps.Clone(s.sessions.orders)
	for _, f := range []session.OrderField{session.OrderTier, session.OrderPriority, session.OrderState, session.OrderRequestedStartsAt} {
		delete(m, f)
	}
	return s.sessions.spec, m
}

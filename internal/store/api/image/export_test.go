package imagestore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[image.OrderField]) { return s.spec, s.orders }

// SessionSpecOf exposes the search Spec and the order map of the sessions the store lists
// under its entity, without the orders on sessions columns that have no index yet: tier,
// priority, state and requested_starts_at.
func SessionSpecOf(s *Store) (*search.Spec, search.OrderMap[session.OrderField]) {
	m := maps.Clone(s.sessionOrders)
	for _, f := range []session.OrderField{session.OrderTier, session.OrderPriority, session.OrderState, session.OrderRequestedStartsAt} {
		delete(m, f)
	}
	return s.sessionSpec, m
}

package agentstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests, without the order by
// first_contact_at: `ix_agents_first_contact_at` serves the ascending order only, not the
// descending one with NULLS LAST. Remove the exclusion when a migration adds the index
// `agents(first_contact_at DESC NULLS LAST, id DESC)`.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[agent.OrderField]) {
	m := maps.Clone(s.orders)
	delete(m, agent.OrderFirstContactAt)
	return s.spec, m
}

// ResourceSpecOf exposes the search Spec and the order map of the agent resources to the tests.
func ResourceSpecOf(s *Store) (*search.Spec, search.OrderMap[agent.ResourceOrderField]) {
	return s.resSpec, s.resOrders
}

// SessionSpecOf exposes the search Spec and the order map of the sessions of an agent to the
// tests, without the orders by tier, priority, state and requested_starts_at: sessions has no
// index for them. Remove the exclusions when a migration adds the indexes.
func SessionSpecOf(s *Store) (*search.Spec, search.OrderMap[session.OrderField]) {
	m := maps.Clone(s.sessionOrders)
	for _, f := range []session.OrderField{session.OrderTier, session.OrderPriority, session.OrderState, session.OrderRequestedStartsAt} {
		delete(m, f)
	}
	return s.sessionSpec, m
}

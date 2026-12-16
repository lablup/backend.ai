package agentstore

import (
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[agent.OrderField]) {
	return s.spec, s.orders
}

// ResourceSpecOf exposes the search Spec and the order map of the agent resources to the tests.
func ResourceSpecOf(s *Store) (*search.Spec, search.OrderMap[agent.ResourceOrderField]) {
	return s.resSpec, s.resOrders
}

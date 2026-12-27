package agentstore

import (
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[agent.OrderField]) { return s.spec, s.orders }

// ResourceSpecOf exposes the search Spec and the order map of the agent resources to the tests.
func ResourceSpecOf(s *Store) (*search.Spec, search.OrderMap[agent.ResourceOrderField]) {
	return s.resSpec, s.resOrders
}

// SessionSpecOf exposes the search Spec and the order map of the sessions of an agent to the tests.
func SessionSpecOf(s *Store) (*search.Spec, search.OrderMap[session.OrderField]) {
	return s.sessionSpec, s.sessionOrders
}

// DeviceSpecOf exposes the search Spec of the devices of a node to the tests.
func DeviceSpecOf(s *Store) *search.Spec { return s.deviceSpec }

// NewFilters builds the filter declaration of a global search, which needs no database.
func NewFilters() search.FilterSpec[agent.Filter] { return newFilters(readable{}) }

package vfolderstore

import (
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[vfolder.OrderField]) { return s.spec, s.orders }

// SessionSpecOf exposes the search Spec and the order map of the sessions the store lists under
// its entity.
func SessionSpecOf(s *Store) (*search.Spec, search.OrderMap[session.OrderField]) {
	return s.sessionSpec, s.sessionOrders
}

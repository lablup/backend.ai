package rolestore

import (
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[role.OrderField]) { return s.spec, s.orders }

// UserSpecOf exposes the search Spec and the order map of the role and user relations to the tests.
func UserSpecOf(s *Store) (*search.Spec, search.OrderMap[role.UserOrderField]) {
	return s.userSpec, s.userOrders
}

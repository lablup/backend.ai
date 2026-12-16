package sessiongroupstore

import (
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[sessiongroup.OrderField]) {
	return s.spec, s.orders
}

package retentionpolicystore

import (
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[retentionpolicy.OrderField]) {
	return s.spec, s.orders
}

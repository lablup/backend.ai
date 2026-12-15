package errorlogstore

import (
	"github.com/lablup/backend.ai/internal/domain/errorlog"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[errorlog.OrderField]) {
	return s.spec, s.orders
}

package artifactstoragestore

import (
	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[artifactstorage.OrderField]) {
	return s.spec, s.orders
}

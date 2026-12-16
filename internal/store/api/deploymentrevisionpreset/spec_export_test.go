package deploymentrevisionpresetstore

import (
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[deploymentrevisionpreset.OrderField]) {
	return s.spec, s.orders
}

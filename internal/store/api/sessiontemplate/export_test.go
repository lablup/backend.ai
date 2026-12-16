package sessiontemplatestore

import (
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf returns the search spec and the order map of the store for the index check.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[sessiontemplate.OrderField]) {
	return s.spec, s.orders
}

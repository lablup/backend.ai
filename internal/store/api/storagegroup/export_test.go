package storagegroupstore

import (
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[storagegroup.OrderField]) {
	return s.spec, s.orders
}

// NewSpec and NewFilters build the search Spec and the filter declaration, which need no
// database.
func NewSpec() (*search.Spec, error) { return newSpec() }

func NewFilters() search.FilterSpec[storagegroup.Filter] { return newFilters() }

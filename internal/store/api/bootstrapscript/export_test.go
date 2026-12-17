package bootstrapscriptstore

import (
	"github.com/lablup/backend.ai/internal/domain/bootstrapscript"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map of the scripts to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[bootstrapscript.OrderField]) {
	return s.spec, s.orders
}

// RevisionSpecOf exposes the search Spec and the order map of the revisions to the tests.
func RevisionSpecOf(s *Store) (*search.Spec, search.OrderMap[bootstrapscript.RevisionOrderField]) {
	return s.revSpec, s.revisionSort
}

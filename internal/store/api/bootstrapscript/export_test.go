package bootstrapscriptstore

import (
	"maps"

	"github.com/lablup/backend.ai/internal/domain/bootstrapscript"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

// SpecOf exposes the search Spec and the order map of the scripts to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[bootstrapscript.OrderField]) {
	return s.spec, s.orders
}

// RevisionSpecOf exposes the search Spec and the order map of the revisions to the tests,
// without the orders by revision number and by creation time: the table has no index for them.
// Remove the exclusions when a migration adds the indexes
// `bootstrap_script_revisions(revision_number, id)` and
// `bootstrap_script_revisions(created_at, id)`.
func RevisionSpecOf(s *Store) (*search.Spec, search.OrderMap[bootstrapscript.RevisionOrderField]) {
	m := maps.Clone(s.revisionSort)
	delete(m, bootstrapscript.OrderRevisionNumber)
	delete(m, bootstrapscript.OrderRevisionCreatedAt)
	return s.revSpec, m
}

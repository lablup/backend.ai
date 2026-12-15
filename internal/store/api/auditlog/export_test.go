package auditlogstore

import "github.com/lablup/backend.ai/internal/store/api/search"

// SpecOf exposes the search Spec to the tests.
func SpecOf(s *Store) *search.Spec { return s.spec }

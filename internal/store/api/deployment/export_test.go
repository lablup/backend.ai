package deploymentstore

import (
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.OrderField]) { return s.spec, s.orders }

// FillerOf returns the rows of the table as the standard.Filler of a search page.
func FillerOf(s *Store) standard.Filler[deployment.Deployment] { return s.rows }

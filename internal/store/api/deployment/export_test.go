package deploymentstore

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[deployment.OrderField]) { return s.spec, s.orders }

// The rows of the table fill the current revision of a search page.
func TestRowsAreAFiller(*testing.T) {
	var _ standard.Filler[deployment.Deployment] = deploymentRows{}
}

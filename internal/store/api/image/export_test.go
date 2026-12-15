package imagestore

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[image.OrderField]) { return s.spec, s.orders }

// TestImageRowsIsAFiller fails to compile when imageRows is not a standard.Filler, which
// GlobalSearch fills a page with.
func TestImageRowsIsAFiller(t *testing.T) {
	var _ standard.Filler[image.Image] = imageRows{}
}

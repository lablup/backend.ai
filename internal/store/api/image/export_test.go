package imagestore

import (
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// SpecOf exposes the search Spec and the order map to the tests.
func SpecOf(s *Store) (*search.Spec, search.OrderMap[image.OrderField]) { return s.spec, s.orders }

// RowsFiller returns the rows of the images as the standard.Filler that GlobalSearch fills a
// page with.
func RowsFiller(s *Store) standard.Filler[image.Image] { return imageRows{s: s} }

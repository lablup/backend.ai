package imagestore

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// TestImageRowsIsAFiller fails to compile when imageRows is not a standard.Filler, which
// GlobalSearch fills a page with.
func TestImageRowsIsAFiller(t *testing.T) {
	var _ standard.Filler[image.Image] = imageRows{}
}

// TestImageRowsIsBulkRows fails to compile when imageRows is not a standard.BulkRows, which
// BulkGet reads all its ids with.
func TestImageRowsIsBulkRows(t *testing.T) {
	var _ standard.BulkRows[entity.ImageID, image.Image] = imageRows{}
}

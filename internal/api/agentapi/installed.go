package agentapi

import (
	"context"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxPageLimit is the page size limit of the installed images, the one of the searches.
const MaxPageLimit = 100

// ImageReader reads the images by id: the image Ops. The images of an agent are read through
// it, so the gate of the image read applies.
type ImageReader interface {
	BulkGet(ctx context.Context, ids []entity.ImageID) (query.Partial[entity.ImageID, image.Image], error)
}

// InstalledImageReader reads the images installed on an agent: the ids from the agent Ops, the
// images from the image Ops.
type InstalledImageReader struct {
	Agents Ops
	Images ImageReader
}

// Page returns one page of the images installed on an agent, in the order of
// the agent's report. An image the acting user may not read is not in the page. The ids are
// read from the image Ops image.MaxBulkItems at a time, so the page and the total hold at any
// count of images.
func (r InstalledImageReader) Page(ctx context.Context, id entity.AgentID, page query.Page) (query.Result[image.Image], error) {
	if limit := page.EffectiveLimit(); limit > MaxPageLimit {
		return query.Result[image.Image]{}, InvalidFilter(fmt.Sprintf("limit %d is over the maximum %d", limit, MaxPageLimit))
	}
	ids, err := r.Agents.InstalledImages(ctx, id)
	if err != nil {
		return query.Result[image.Image]{}, err
	}
	readable := make([]image.Image, 0, len(ids))
	for from := 0; from < len(ids); from += image.MaxBulkItems {
		chunk := ids[from:min(from+image.MaxBulkItems, len(ids))]
		got, err := r.Images.BulkGet(ctx, chunk)
		if err != nil {
			return query.Result[image.Image]{}, err
		}
		byID := make(map[entity.ImageID]image.Image, len(got.Successes))
		for _, v := range got.Successes {
			byID[v.ID] = v
		}
		for _, imgID := range chunk {
			if v, ok := byID[imgID]; ok {
				readable = append(readable, v)
			}
		}
	}
	start := min(page.EffectiveOffset(), len(readable))
	end := start + min(page.EffectiveLimit(), len(readable)-start)
	return query.Result[image.Image]{Items: readable[start:end], Total: len(readable)}, nil
}

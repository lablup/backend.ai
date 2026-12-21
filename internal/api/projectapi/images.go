package projectapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ImageReader searches the images a project may use: the image Ops. It needs the READ of the
// project and no permission on the namespaces of the images.
type ImageReader interface {
	SearchOfProject(ctx context.Context, id entity.ProjectID, in image.SearchInput) (query.Result[image.Image], error)
}

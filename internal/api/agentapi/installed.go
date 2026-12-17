package agentapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ImageReader searches the images installed on an agent: the image Ops. It needs the READ of the
// agent, and an image the acting user may not read is not in the result.
type ImageReader interface {
	SearchInstalled(ctx context.Context, id entity.AgentID, in image.SearchInput) (query.Result[image.Image], error)
}

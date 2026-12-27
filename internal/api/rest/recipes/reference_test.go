package recipesrest

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// countedImages keeps the size of each bulk get.
type countedImages struct{ sizes []int }

func (c *countedImages) BulkGet(_ context.Context, ids []entity.ImageID) (query.Partial[entity.ImageID, image.Image], error) {
	c.sizes = append(c.sizes, len(ids))
	return query.Partial[entity.ImageID, image.Image]{}, nil
}

// The images of a revision are read in bulk gets of the size one takes, each image once.
func TestTheImagesOfARevisionAreReadInBulk(t *testing.T) {
	settings := func(id uuid.UUID) recipe.Settings {
		ref := recipe.NewReference(id)
		return &recipe.SessionSettings{GroupValues: recipe.GroupValues{ImageID: &ref}}
	}
	common := uuid.Must(uuid.NewV7())
	revision := recipe.SavedRevision{Common: settings(common)}
	for range image.MaxBulkItems {
		for _, s := range []recipe.Settings{settings(uuid.Must(uuid.NewV7())), settings(common)} {
			revision.Configurations = append(revision.Configurations,
				recipe.SavedConfiguration{Configuration: recipe.Configuration{Settings: s}})
		}
	}
	images := &countedImages{}
	h := &Handler{ops: Ops{Images: images}}
	all := []recipe.Settings{revision.Common}
	for _, c := range revision.Configurations {
		all = append(all, c.Settings)
	}
	_, err := h.readable(t.Context(), all, nil)
	require.NoError(t, err)
	require.Equal(t, []int{image.MaxBulkItems, 1}, images.sizes)
}

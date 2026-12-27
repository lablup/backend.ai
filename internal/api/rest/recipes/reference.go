package recipesrest

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/recipes/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// references are the images and default folders the caller may read.
type references struct {
	images, folders map[uuid.UUID]bool
}

// readable reads the images of the settings and the default folders of the inputs, each kind in
// bulk gets of the size a bulk get takes.
func (h *Handler) readable(ctx context.Context, settings []recipe.Settings, inputs []recipe.Input) (references, error) {
	var images, folders []uuid.UUID
	for _, s := range settings {
		for _, r := range recipeapi.ImageReferences(s) {
			if r.ImageID != nil {
				images = append(images, *r.ImageID)
			}
		}
	}
	for _, in := range inputs {
		if id, ok := recipeapi.DefaultFolder(in); ok {
			folders = append(folders, id)
		}
	}
	out := references{images: map[uuid.UUID]bool{}, folders: map[uuid.UUID]bool{}}
	for chunk := range slices.Chunk(distinct(images), image.MaxBulkItems) {
		ids := make([]entity.ImageID, len(chunk))
		for i, id := range chunk {
			ids[i] = entity.NewID[entity.ImageKind](id)
		}
		res, err := h.ops.Images.BulkGet(ctx, ids)
		if err != nil {
			return out, err
		}
		for _, found := range res.Successes {
			out.images[found.ID.UUID()] = true
		}
	}
	for chunk := range slices.Chunk(distinct(folders), vfolder.MaxBulkItems) {
		ids := make([]entity.VFolderID, len(chunk))
		for i, id := range chunk {
			ids[i] = entity.NewID[entity.VFolderKind](id)
		}
		res, err := h.ops.VFolders.BulkGet(ctx, ids)
		if err != nil {
			return out, err
		}
		for _, found := range res.Successes {
			out.folders[found.ID.UUID()] = true
		}
	}
	return out, nil
}

// distinct is ids with each id once.
func distinct(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(ids))
	return slices.DeleteFunc(ids, func(id uuid.UUID) bool {
		twice := seen[id]
		seen[id] = true
		return twice
	})
}

// imageResponses lists the images the settings refer to.
func (r references) imageResponses(s recipe.Settings) []gen.RecipeImageReference {
	out := []gen.RecipeImageReference{}
	for _, v := range recipeapi.ImageReferences(s) {
		item := gen.RecipeImageReference{Path: v.Path, Deleted: v.ImageID == nil}
		if v.ImageID != nil && r.images[*v.ImageID] {
			item.ImageId = v.ImageID
		}
		out = append(out, item)
	}
	return out
}

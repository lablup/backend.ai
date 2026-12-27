package resolver

import (
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// recipeImageReferences lists the images the settings refer to. The image of one that is not
// deleted is the stub that carries the id; its resolver reads the node with the READ of the
// image, so the id is in no other field of the answer.
func recipeImageReferences(s recipe.Settings) []*gen.RecipeImageReference {
	out := []*gen.RecipeImageReference{}
	for _, r := range recipeapi.ImageReferences(s) {
		v := &gen.RecipeImageReference{Path: r.Path, Deleted: r.ImageID == nil}
		if r.ImageID != nil {
			v.Image = &gen.Image{EntityID: *r.ImageID}
		}
		out = append(out, v)
	}
	return out
}

// recipeDefaultFolder is the stub of the default folder of an input, nil for an input with no
// default folder.
func recipeDefaultFolder(in recipe.Input) *gen.VFolder {
	id, ok := recipeapi.DefaultFolder(in)
	if !ok {
		return nil
	}
	return &gen.VFolder{EntityID: id}
}

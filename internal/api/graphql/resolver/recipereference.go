package resolver

import (
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// recipeImageReferences lists the images the settings refer to. The image of one that is not
// deleted is the stub that carries the id; its resolver reads the node with the READ of the
// image, so the id is in no other field of the answer.
func recipeImageReferences(s recipe.Settings) []*gen.RecipeImageReference {
	_, references := recipe.Split(s)
	out := []*gen.RecipeImageReference{}
	for _, r := range references {
		if r.Kind != recipe.ReferenceImage {
			continue
		}
		id, ok := r.Reference.ID()
		v := &gen.RecipeImageReference{Path: r.Path, Deleted: !ok}
		if ok {
			v.Image = &gen.Image{EntityID: id}
		}
		out = append(out, v)
	}
	return out
}

// recipeDefaultFolder is the stub of the default folder of an input, nil for an input with no
// default folder, which is also the form of a deleted one.
func recipeDefaultFolder(in recipe.Input) *gen.VFolder {
	if in.DefaultVFolderID == nil {
		return nil
	}
	id, ok := in.DefaultVFolderID.ID()
	if !ok {
		return nil
	}
	return &gen.VFolder{EntityID: id}
}

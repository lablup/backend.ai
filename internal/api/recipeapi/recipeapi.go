// Package recipeapi holds the operations of the recipe the API calls and the form an answer
// gives its settings.
package recipeapi

import (
	"context"
	"encoding/json/jsontext"
	"slices"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/capability"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// Ops are the operations of the recipe the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[recipe.CreateInput, recipe.Recipe]
	capability.Getter[recipeentity.RecipeID, recipe.Recipe]
	// GetRevision reads a revision, current or not, with its recipe.
	GetRevision(ctx context.Context, id recipeentity.RevisionID) (recipe.RevisionOf, error)
}

// Settings writes stored settings as an answer gives them: without the images they refer to,
// whose READ the READ of a recipe does not give.
func Settings(s recipe.Settings) (jsontext.Value, error) {
	bare, references := recipe.Split(s)
	shown, err := recipe.Join(bare, slices.DeleteFunc(references, func(r recipe.PlacedReference) bool {
		return r.Kind == recipe.ReferenceImage
	}))
	if err != nil {
		return nil, err
	}
	return recipe.Marshal(shown)
}

// ImageReference is an image the settings refer to. ImageID is nil for a purged image.
type ImageReference struct {
	Path    string
	ImageID *uuid.UUID
}

// ImageReferences lists the images the settings refer to. An answer gives the id of one only
// to a caller that may read the image.
func ImageReferences(s recipe.Settings) []ImageReference {
	_, references := recipe.Split(s)
	out := []ImageReference{}
	for _, r := range references {
		if r.Kind != recipe.ReferenceImage {
			continue
		}
		v := ImageReference{Path: r.Path}
		if id, ok := r.Reference.ID(); ok {
			v.ImageID = &id
		}
		out = append(out, v)
	}
	return out
}

// DefaultFolder is the default folder of an input; false for an input with no default folder,
// which is also the form of a purged one.
func DefaultFolder(in recipe.Input) (uuid.UUID, bool) {
	if in.DefaultVFolderID == nil {
		return uuid.UUID{}, false
	}
	return in.DefaultVFolderID.ID()
}

// InputError is the error of an input of a create that cannot be converted.
func InputError(msg string) error {
	return errcode.NewEntity(recipe.Type(), errcode.Create, errcode.InvalidInput).WithMsg(msg)
}

// SetScope sets the scope type of in, whose project and user ids are set. public is the
// public field of the input, the scope when neither id is set.
func SetScope(in *recipe.CreateInput, public *bool) error {
	switch {
	case in.ProjectID != nil:
		in.ScopeType = recipe.ScopeProject
	case in.UserID != nil:
		in.ScopeType = recipe.ScopeUser
	case public != nil && *public:
		in.ScopeType = recipe.ScopePublic
	default:
		return InputError("scope: public is true")
	}
	return nil
}

// CommonSettings reads the common settings of a new recipe.
func CommonSettings(kind recipe.Kind, raw []byte) (recipe.Settings, error) {
	return recipe.ParseAt(kind, "common: ", raw)
}

// ConfigurationSettings reads the settings of the configuration of name of a new recipe.
func ConfigurationSettings(kind recipe.Kind, name string, raw []byte) (recipe.Settings, error) {
	return recipe.ParseAt(kind, "configurations."+name+": ", raw)
}

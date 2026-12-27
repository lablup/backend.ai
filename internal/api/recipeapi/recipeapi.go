// Package recipeapi holds the operations of the recipe the API calls and the form an answer
// gives its settings.
package recipeapi

import (
	"encoding/json/jsontext"
	"slices"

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

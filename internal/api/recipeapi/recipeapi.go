// Package recipeapi holds the operations of the recipe the API calls and the form an answer
// gives its settings.
package recipeapi

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/capability"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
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

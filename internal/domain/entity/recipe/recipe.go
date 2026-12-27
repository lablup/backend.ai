// Package recipe holds the kind and the ID type of a recipe.
package recipe

import "github.com/lablup/backend.ai/internal/domain/entity"

// Kind is the entity kind of a recipe: the saved settings a session, a deployment or a model
// deployment starts from (BEP-1106).
type Kind struct{}

// Type returns "recipe".
func (Kind) Type() entity.Type { return "recipe" }

// RecipeID identifies a recipe.
type RecipeID = entity.ID[Kind]

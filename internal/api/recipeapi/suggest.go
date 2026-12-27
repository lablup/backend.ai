package recipeapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// Suggester computes the suggestions of a recipe.
type Suggester interface {
	Suggest(ctx context.Context, in recipe.SuggestInput) (recipe.SuggestResult, error)
}

package recipeapi

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// InvalidFilter refuses a value of a filter or an order of a recipe search.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(recipe.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

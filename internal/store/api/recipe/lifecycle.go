package recipestore

import (
	"context"

	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// Update changes the name and the description the input gives. A deleted recipe is a
// conflict, and so is a name another recipe of the scope has.
func (s *Store) Update(ctx context.Context, id recipeentity.RecipeID, in recipe.UpdateInput) (recipe.Recipe, error) {
	return standard.Update(ctx, s.std, s.rows, recipe.UpdateItem{ID: id, Input: in})
}

// PartialBulkUpdate updates each recipe of items. An item that fails is in Failed and does not
// undo the others.
func (s *Store) PartialBulkUpdate(ctx context.Context, items []recipe.UpdateItem) (query.Partial[recipeentity.RecipeID, recipe.Recipe], error) {
	return standard.PartialBulkUpdate(ctx, s.std, s.rows, items)
}

// SoftDelete changes state to deleted. A deleted recipe stays as it is.
func (s *Store) SoftDelete(ctx context.Context, id recipeentity.RecipeID) (recipe.Recipe, error) {
	return standard.SoftDelete(ctx, s.std, s.rows, id)
}

// Restore changes state to ready while the project or the user of the recipe is ready. A name
// another recipe of the scope has is a conflict.
func (s *Store) Restore(ctx context.Context, id recipeentity.RecipeID) (recipe.Recipe, error) {
	return standard.Restore(ctx, s.std, s.rows, id)
}

// PartialBulkSoftDelete soft deletes each recipe of ids.
func (s *Store) PartialBulkSoftDelete(ctx context.Context, ids []recipeentity.RecipeID) (query.Partial[recipeentity.RecipeID, recipe.Recipe], error) {
	return standard.PartialBulkSoftDelete(ctx, s.std, s.rows, ids)
}

// PartialBulkRestore restores each recipe of ids.
func (s *Store) PartialBulkRestore(ctx context.Context, ids []recipeentity.RecipeID) (query.Partial[recipeentity.RecipeID, recipe.Recipe], error) {
	return standard.PartialBulkRestore(ctx, s.std, s.rows, ids)
}

// Purge deletes a deleted recipe with its revisions at once and returns it as it was. The
// workloads that started from it keep their settings and lose the reference. A recipe that is
// not deleted is a conflict.
func (s *Store) Purge(ctx context.Context, id recipeentity.RecipeID) (recipe.Recipe, error) {
	return standard.PurgeNow(ctx, s.std, s.rows, id)
}

// PartialBulkPurge purges each recipe of ids, each in its own savepoint.
func (s *Store) PartialBulkPurge(ctx context.Context, ids []recipeentity.RecipeID) (query.Partial[recipeentity.RecipeID, recipe.Recipe], error) {
	return standard.PartialBulkPurgeNow(ctx, s.std, s.rows, ids)
}

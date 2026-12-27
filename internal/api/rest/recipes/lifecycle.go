package recipesrest

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/recipeapi"
	"github.com/lablup/backend.ai/internal/api/rest/recipes/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func recipeID(id openapi_types.UUID) recipeentity.RecipeID {
	return entity.NewID[recipeentity.Kind](id)
}

func recipeIDs(ids []openapi_types.UUID) []recipeentity.RecipeID {
	out := make([]recipeentity.RecipeID, len(ids))
	for i, id := range ids {
		out[i] = recipeID(id)
	}
	return out
}

func updateInput(b gen.UpdateRecipeInput) recipe.UpdateInput {
	return recipe.UpdateInput{Name: b.Name, Description: b.Description}
}

// UpdateRecipe changes the name and the description sent.
func (h *Handler) UpdateRecipe(ctx context.Context, req gen.UpdateRecipeRequestObject) (gen.UpdateRecipeResponseObject, error) {
	v, err := h.ops.Recipes.Update(ctx, recipeID(req.RecipeId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateRecipe200JSONResponse(response(v)), nil
}

// DeleteRecipe soft deletes a recipe.
func (h *Handler) DeleteRecipe(ctx context.Context, req gen.DeleteRecipeRequestObject) (gen.DeleteRecipeResponseObject, error) {
	v, err := h.ops.Recipes.SoftDelete(ctx, recipeID(req.RecipeId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteRecipe200JSONResponse(response(v)), nil
}

// RestoreRecipe restores a soft deleted recipe.
func (h *Handler) RestoreRecipe(ctx context.Context, req gen.RestoreRecipeRequestObject) (gen.RestoreRecipeResponseObject, error) {
	v, err := h.ops.Recipes.Restore(ctx, recipeID(req.RecipeId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreRecipe200JSONResponse(response(v)), nil
}

// PurgeRecipe deletes a soft deleted recipe.
func (h *Handler) PurgeRecipe(ctx context.Context, req gen.PurgeRecipeRequestObject) (gen.PurgeRecipeResponseObject, error) {
	v, err := h.ops.Recipes.Purge(ctx, recipeID(req.RecipeId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeRecipe200JSONResponse(response(v)), nil
}

// PartialBulkUpdateRecipe updates each recipe of the items.
func (h *Handler) PartialBulkUpdateRecipe(ctx context.Context, req gen.PartialBulkUpdateRecipeRequestObject) (gen.PartialBulkUpdateRecipeResponseObject, error) {
	items := make([]recipe.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = recipe.UpdateItem{ID: recipeID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.Recipes.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateRecipe200JSONResponse(payload(res)), nil
}

// PartialBulkDeleteRecipe soft deletes each recipe of the ids.
func (h *Handler) PartialBulkDeleteRecipe(ctx context.Context, req gen.PartialBulkDeleteRecipeRequestObject) (gen.PartialBulkDeleteRecipeResponseObject, error) {
	res, err := h.ops.Recipes.PartialBulkSoftDelete(ctx, recipeIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteRecipe200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreRecipe restores each recipe of the ids.
func (h *Handler) PartialBulkRestoreRecipe(ctx context.Context, req gen.PartialBulkRestoreRecipeRequestObject) (gen.PartialBulkRestoreRecipeResponseObject, error) {
	res, err := h.ops.Recipes.PartialBulkRestore(ctx, recipeIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreRecipe200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeRecipe deletes each soft deleted recipe of the ids.
func (h *Handler) PartialBulkPurgeRecipe(ctx context.Context, req gen.PartialBulkPurgeRecipeRequestObject) (gen.PartialBulkPurgeRecipeResponseObject, error) {
	res, err := h.ops.Recipes.PartialBulkPurge(ctx, recipeIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeRecipe200JSONResponse(payload(res)), nil
}

// payload converts the answer of a partial bulk write.
func payload(res query.Partial[recipeentity.RecipeID, recipe.Recipe]) gen.PartialBulkRecipePayload {
	out := gen.PartialBulkRecipePayload{
		Successes: make([]gen.Recipe, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: recipeapi.FailureMessage(f.Err)})
	}
	return out
}

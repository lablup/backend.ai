package recipesrest

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/rest/recipes/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// VerifyRecipeDevice marks a device of a run configuration as verified.
func (h *Handler) VerifyRecipeDevice(ctx context.Context, req gen.VerifyRecipeDeviceRequestObject) (gen.VerifyRecipeDeviceResponseObject, error) {
	v, err := h.ops.Recipes.VerifyDevice(ctx, deviceMark(req.RecipeId, *req.Body))
	if err != nil {
		return nil, err
	}
	return gen.VerifyRecipeDevice200JSONResponse(supportResponse(v)), nil
}

// UnverifyRecipeDevice removes the verified mark of a device of a run configuration.
func (h *Handler) UnverifyRecipeDevice(ctx context.Context, req gen.UnverifyRecipeDeviceRequestObject) (gen.UnverifyRecipeDeviceResponseObject, error) {
	v, err := h.ops.Recipes.UnverifyDevice(ctx, deviceMark(req.RecipeId, *req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnverifyRecipeDevice200JSONResponse(supportResponse(v)), nil
}

func deviceMark(id openapi_types.UUID, b gen.RecipeDeviceInput) recipe.DeviceMarkInput {
	out := recipe.DeviceMarkInput{
		RecipeID:        entity.NewID[recipeentity.Kind](id),
		ConfigurationID: entity.NewFieldID[recipeentity.ConfigurationKind](b.ConfigurationId),
	}
	if b.DeviceModelId != nil {
		m := deviceModelID(*b.DeviceModelId)
		out.DeviceModelID = &m
	}
	return out
}

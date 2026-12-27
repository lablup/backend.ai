package resolver

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func recipeDeviceMark(id uuid.UUID, in gen.RecipeDeviceInput) recipe.DeviceMarkInput {
	out := recipe.DeviceMarkInput{
		RecipeID:        recipeID(id),
		ConfigurationID: entity.NewFieldID[recipeentity.ConfigurationKind](in.ConfigurationID),
	}
	if in.DeviceModelID != nil {
		m := deviceModelID(*in.DeviceModelID)
		out.DeviceModelID = &m
	}
	return out
}

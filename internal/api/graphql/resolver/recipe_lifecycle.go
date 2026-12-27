package resolver

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/recipeapi"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func recipeIDs(ids []uuid.UUID) []recipeentity.RecipeID {
	out := make([]recipeentity.RecipeID, len(ids))
	for i, id := range ids {
		out[i] = recipeID(id)
	}
	return out
}

func recipeUpdateInput(in gen.UpdateRecipeInput) recipe.UpdateInput {
	return recipe.UpdateInput{Name: in.Name, Description: optionalString(in.Description.ValueOK())}
}

// recipeAnswer converts the answer of a write of one recipe.
func recipeAnswer(v recipe.Recipe, err error) (*gen.Recipe, error) {
	if err != nil {
		return nil, err
	}
	return recipeNode(v)
}

// recipePayload converts the answer of a partial bulk write.
func recipePayload(res query.Partial[recipeentity.RecipeID, recipe.Recipe], err error) (*gen.PartialBulkRecipePayload, error) {
	if err != nil {
		return nil, err
	}
	out := &gen.PartialBulkRecipePayload{
		Successes: make([]*gen.Recipe, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		node, err := recipeNode(v)
		if err != nil {
			return nil, err
		}
		out.Successes = append(out.Successes, node)
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: recipeapi.FailureMessage(f.Err)})
	}
	return out, nil
}

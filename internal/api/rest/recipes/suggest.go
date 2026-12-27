package recipesrest

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/recipes/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// RecipeSuggestions suggests what a recipe can start with.
func (h *Handler) RecipeSuggestions(ctx context.Context, req gen.RecipeSuggestionsRequestObject) (gen.RecipeSuggestionsResponseObject, error) {
	v, err := h.ops.Recipes.Suggest(ctx, suggestInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.RecipeSuggestions200JSONResponse(suggestionsResponse(v)), nil
}

func suggestInput(in gen.RecipeSuggestionsInput) recipe.SuggestInput {
	out := recipe.SuggestInput{RecipeID: entity.NewID[recipeentity.Kind](in.RecipeId)}
	if id := in.RevisionId; id != nil {
		out.RevisionID = new(entity.NewFieldID[recipeentity.RevisionKind](*id))
	}
	if id := in.ProjectId; id != nil {
		out.ProjectID = new(entity.NewID[entity.ProjectKind](*id))
	}
	if id := in.DeploymentId; id != nil {
		out.DeploymentID = new(entity.NewID[entity.DeploymentKind](*id))
	}
	if n := in.Replicas; n != nil {
		// The request validator bounds it.
		out.Replicas = new(int32(*n))
	}
	return out
}

func suggestionsResponse(v recipe.SuggestResult) gen.RecipeSuggestionResult {
	configurations := map[string]uuid.UUID{}
	for _, c := range v.Revision.Configurations {
		configurations[c.Name] = c.ID.UUID()
	}
	out := gen.RecipeSuggestionResult{
		RevisionId:  new(v.Revision.ID.UUID()),
		Suggestions: []gen.RecipeSuggestion{},
		Exclusions:  []gen.RecipeExclusion{},
	}
	for _, s := range v.Suggested {
		waits := []gen.RecipeWait{}
		for _, w := range s.Waits {
			waits = append(waits, gen.RecipeWait(w))
		}
		out.Suggestions = append(out.Suggestions, gen.RecipeSuggestion{
			ResourceGroupId: setUUID(s.ResourceGroupID.UUID()), ConfigurationId: setUUID(configurations[s.Configuration]),
			DeviceModelId: setUUID(s.DeviceModelID.UUID()), Verified: s.Verified, StartsNow: len(s.Waits) == 0,
			Waits: waits, InputsToChoose: append([]string{}, s.InputsToChoose...),
		})
	}
	for _, x := range v.Excluded {
		reasons := []gen.RecipeExclusionReason{}
		for _, r := range x.Reasons {
			reason := gen.RecipeExclusionReason{
				Type:  gen.RecipeExclusionType(strings.ReplaceAll(string(r.Type), "-", "_")),
				Paths: append([]string{}, r.References...),
			}
			if r.Text != "" {
				reason.Message = new(r.Text)
			}
			if r.Type == recipe.ExcludedMemory {
				reason.MinMemory, reason.Memory = new(r.MinMemory), new(r.Memory)
			}
			reasons = append(reasons, reason)
		}
		out.Exclusions = append(out.Exclusions, gen.RecipeExclusion{
			ResourceGroupId: setUUID(x.ResourceGroupID.UUID()), ConfigurationId: setUUID(configurations[x.Configuration]),
			DeviceModelId: setUUID(x.DeviceModelID.UUID()), Reasons: reasons,
		})
	}
	return out
}

// setUUID is nil for the zero id, which stands for no entity.
func setUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

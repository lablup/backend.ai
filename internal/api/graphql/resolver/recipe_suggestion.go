package resolver

import (
	"slices"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func recipeSuggestInput(in gen.RecipeSuggestionsInput) (recipe.SuggestInput, error) {
	out := recipe.SuggestInput{
		RecipeID: recipeID(in.RecipeID), ProjectID: idPtr[entity.ProjectKind](in.ProjectID),
		DeploymentID: idPtr[entity.DeploymentKind](in.DeploymentID),
	}
	if in.RevisionID != nil {
		out.RevisionID = new(entity.NewFieldID[recipeentity.RevisionKind](*in.RevisionID))
	}
	var err error
	out.Replicas, err = checkedInt32(errcode.Read, "replicas", in.Replicas)
	return out, err
}

func recipeSuggestions(v recipe.SuggestResult) *gen.RecipeSuggestionsPayload {
	out := &gen.RecipeSuggestionsPayload{
		RevisionID:  v.RevisionID.UUID(),
		Suggestions: []*gen.RecipeSuggestion{},
		Exclusions:  []*gen.RecipeExclusion{},
	}
	for _, s := range v.Suggested {
		waits := []gen.RecipeWait{}
		for _, w := range s.Waits {
			waits = append(waits, templateEnum[gen.RecipeWait](string(w)))
		}
		out.Suggestions = append(out.Suggestions, &gen.RecipeSuggestion{
			ResourceGroupID: s.ResourceGroupID.UUID(), ConfigurationID: v.ConfigurationIDs[s.Configuration].UUID(),
			ConfigurationName: s.Configuration, DeviceModelID: setUUID(s.DeviceModelID.UUID()), Verified: s.Verified,
			StartsNow: len(s.Waits) == 0, Waits: waits, InputsToChoose: append([]string{}, s.InputsToChoose...),
		})
	}
	for _, x := range v.Excluded {
		reasons := []*gen.RecipeExclusionReason{}
		for _, r := range x.Reasons {
			reason := &gen.RecipeExclusionReason{
				Type: templateEnum[gen.RecipeExclusionType](string(r.Type)), Paths: append([]string{}, r.References...),
			}
			if r.Text != "" {
				reason.Message = new(r.Text)
			}
			if r.Type == recipe.ExcludedMemory {
				reason.MinMemory, reason.Memory = new(r.MinMemory), new(r.Memory)
			}
			reasons = append(reasons, reason)
		}
		out.Exclusions = append(out.Exclusions, &gen.RecipeExclusion{
			ResourceGroupID: setUUID(x.ResourceGroupID.UUID()), ConfigurationID: v.ConfigurationIDs[x.Configuration].UUID(),
			ConfigurationName: x.Configuration, DeviceModelID: setUUID(x.DeviceModelID.UUID()),
			Reasons: slices.Clip(reasons),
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

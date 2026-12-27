package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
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

// recipeSuggestions converts the suggestions of a revision. The configurations and the revision
// are made from what the suggestions were computed from; the resource groups and the device
// models are the stubs that carry the id.
func recipeSuggestions(id recipeentity.RecipeID, v recipe.SuggestResult) (*gen.RecipeSuggestionsPayload, error) {
	revision, err := recipeRevisionNode(id, v.Revision)
	if err != nil {
		return nil, err
	}
	configurations := map[string]*gen.RecipeConfiguration{}
	for _, c := range revision.Configurations {
		configurations[c.Name] = c
	}
	out := &gen.RecipeSuggestionsPayload{
		Revision:    revision,
		Suggestions: []*gen.RecipeSuggestion{},
		Exclusions:  []*gen.RecipeExclusion{},
	}
	for _, s := range v.Suggested {
		waits := []gen.RecipeWait{}
		for _, w := range s.Waits {
			waits = append(waits, templateEnum[gen.RecipeWait](string(w)))
		}
		out.Suggestions = append(out.Suggestions, &gen.RecipeSuggestion{
			ResourceGroup: resourceGroupStub(s.ResourceGroupID), Configuration: configurations[s.Configuration],
			DeviceModel: deviceModelStub(s.DeviceModelID), Verified: s.Verified,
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
			ResourceGroup: resourceGroupStub(x.ResourceGroupID), Configuration: configurations[x.Configuration],
			DeviceModel: deviceModelStub(x.DeviceModelID), Reasons: reasons,
		})
	}
	return out, nil
}

// resourceGroupStub is nil for the zero id, which stands for no resource group.
func resourceGroupStub(id entity.ResourceGroupID) *gen.ResourceGroup {
	if id.UUID() == uuid.Nil {
		return nil
	}
	return &gen.ResourceGroup{EntityID: id.UUID()}
}

// deviceModelStub is nil for the zero id, which stands for no device model.
func deviceModelStub(id devicemodelentity.DeviceModelID) *gen.DeviceModel {
	if id.UUID() == uuid.Nil {
		return nil
	}
	return &gen.DeviceModel{EntityID: id.UUID()}
}

// recipeResourceGroup reads the resource group of a stub; no stub and an unreadable group are
// nil.
func (r *Resolver) recipeResourceGroup(ctx context.Context, stub *gen.ResourceGroup) (*gen.ResourceGroup, error) {
	if stub == nil {
		return nil, nil
	}
	n, err := r.loadNode(ctx, resourceGroupTypeName, stub.EntityID)
	g, _ := n.(*gen.ResourceGroup)
	return g, err
}

package recipe_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func TestSettleTakesTheFirstSuggestionWithTheNamedValues(t *testing.T) {
	group, other := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())), entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	h100, a100 := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7())), entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	gpu := []recipe.Slot{{SlotName: "cuda.device", Quantity: "1"}}
	configuration := func(name string) recipe.SavedConfiguration {
		return recipe.SavedConfiguration{
			ID: entity.NewFieldID[recipeentity.ConfigurationKind](uuid.Must(uuid.NewV7())),
			Configuration: recipe.Configuration{
				Name: name, Settings: &recipe.SessionSettings{Tag: &name}, Condition: recipe.DeviceCondition{Type: recipe.ConditionNamed},
			},
		}
	}
	kernels := map[recipe.Combination][]bool{
		{ResourceGroupID: group, Configuration: "h100"}: {true}, {ResourceGroupID: other, Configuration: "a100"}: {true},
	}
	got := recipe.SuggestResult{
		GPUKernels: kernels,
		Revision: recipe.SavedRevision{
			Common: &recipe.SessionSettings{GroupValues: recipe.GroupValues{Resources: gpu}},
			Inputs: []recipe.Input{{Name: "model", Type: recipe.InputText, Required: true, Target: recipe.Target{Environ: new("MODEL")}}},
			Configurations: []recipe.SavedConfiguration{
				configuration("h100"), configuration("a100"),
			},
		},
		Suggestions: recipe.Suggestions{
			Suggested: []recipe.Suggestion{
				{Combination: recipe.Combination{ResourceGroupID: group, Configuration: "h100", DeviceModelID: h100}},
				{Combination: recipe.Combination{ResourceGroupID: other, Configuration: "a100", DeviceModelID: a100}},
			},
			Excluded: []recipe.Exclusion{{
				Combination: recipe.Combination{ResourceGroupID: other, Configuration: "h100", DeviceModelID: a100},
				Reasons:     []recipe.ExclusionReason{{Type: recipe.ExcludedNotNamed}},
			}},
		},
	}
	input := func() recipe.StartInput {
		return recipe.StartInput{Kind: recipe.KindSession, Values: map[string]jsontext.Value{"model": jsontext.Value(`"m"`)}}
	}
	settled := func(in recipe.StartInput) []any {
		out, err := recipe.Settle(in, got)
		require.NoError(t, err)
		s := out.Settings.(*recipe.SessionSettings)
		id, ok := s.DeviceModelID.ID()
		require.True(t, ok)
		return []any{*s.Tag, entity.NewID[devicemodelentity.Kind](id), out.ResourceGroupID}
	}

	require.Equal(t, []any{"h100", h100, group}, settled(input()))

	in := input()
	in.ConfigurationID = &got.Revision.Configurations[1].ID
	require.Equal(t, []any{"a100", a100, other}, settled(in))

	in = input()
	in.ResourceGroupID = &other
	require.Equal(t, a100, settled(in)[1])

	// A named combination is never changed to another one, and the refusal tells why.
	in = input()
	in.ConfigurationID, in.DeviceModelID = &got.Revision.Configurations[0].ID, &a100
	_, err := recipe.Settle(in, got)
	require.ErrorIs(t, err, errcode.InvalidInput)
	require.ErrorContains(t, err, "h100: not-named")

	in = input()
	in.Values = nil
	_, err = recipe.Settle(in, got)
	require.ErrorContains(t, err, "inputs.model")
}

// started is the result of one suggestion of a configuration named c of the condition.
func started(condition recipe.ConditionType, gpu []bool) recipe.SuggestResult {
	group := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	return recipe.SuggestResult{
		Revision: recipe.SavedRevision{
			Common: &recipe.SessionSettings{KernelGroups: []recipe.KernelGroup{{Role: "main"}, {Role: "sub"}}},
			Configurations: []recipe.SavedConfiguration{{
				ID: entity.NewFieldID[recipeentity.ConfigurationKind](uuid.Must(uuid.NewV7())),
				Configuration: recipe.Configuration{
					Name: "c", Settings: &recipe.SessionSettings{}, Condition: recipe.DeviceCondition{Type: condition},
				},
			}},
		},
		Suggestions: recipe.Suggestions{Suggested: []recipe.Suggestion{{Combination: recipe.Combination{
			ResourceGroupID: group, Configuration: "c",
			DeviceModelID: entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7())),
		}}}},
		GPUKernels: map[recipe.Combination][]bool{{ResourceGroupID: group, Configuration: "c"}: gpu},
	}
}

func TestDeviceMismatch(t *testing.T) {
	mismatch := func(condition recipe.ConditionType, gpu ...bool) string {
		return recipe.DeviceMismatch(recipe.DeviceCondition{Type: condition}, gpu)
	}
	require.Equal(t, "a CPU configuration requests no GPU", mismatch(recipe.ConditionCPU, false, true))
	require.Equal(t, "a configuration for a GPU requests one", mismatch(recipe.ConditionGeneric, false, false))
	require.Empty(t, mismatch(recipe.ConditionCPU, false))
	require.Empty(t, mismatch(recipe.ConditionNamed, true, false))
}

func TestSettleGivesTheDeviceModelToTheGPUKernels(t *testing.T) {
	out, err := recipe.Settle(recipe.StartInput{Kind: recipe.KindSession}, started(recipe.ConditionNamed, []bool{true, false}))
	require.NoError(t, err)
	groups := out.Settings.(*recipe.SessionSettings).KernelGroups
	require.NotNil(t, groups[0].DeviceModelID)
	require.Nil(t, groups[1].DeviceModelID)
}

func TestSettleTellsWhyAGroupTakesNoConfiguration(t *testing.T) {
	got := started(recipe.ConditionCPU, nil)
	group := got.Suggested[0].ResourceGroupID
	got.Suggested = nil
	got.Refused = []recipe.Refusal{{ResourceGroupID: group, Configuration: "c", Reason: "no image"}}
	_, err := recipe.Settle(recipe.StartInput{Kind: recipe.KindSession}, got)
	require.ErrorContains(t, err, "c: no image")

	other := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	_, err = recipe.Settle(recipe.StartInput{Kind: recipe.KindSession, ResourceGroupID: &other}, got)
	require.ErrorContains(t, err, "no combination")
	require.NotContains(t, err.Error(), "no image")
}

func TestStartInputNamesOneDeviceModel(t *testing.T) {
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	groups := func(ids ...uuid.UUID) recipe.StartInput {
		s := &recipe.SessionSettings{}
		for _, id := range ids {
			ref := recipe.NewReference(id)
			s.KernelGroups = append(s.KernelGroups, recipe.KernelGroup{GroupValues: recipe.GroupValues{DeviceModelID: &ref}})
		}
		return recipe.StartInput{Written: s}
	}
	got, err := groups(a, a).Device()
	require.NoError(t, err)
	require.Equal(t, a, got.UUID())
	_, err = groups(a, b).Device()
	require.ErrorContains(t, err, "two device models")
	in := groups(a)
	in.DeviceModelID = new(entity.NewID[devicemodelentity.Kind](b))
	_, err = in.Device()
	require.ErrorContains(t, err, "two device models")
}

// The errors of the add of a revision are those of an update.
func TestSettleTellsTheOperationOfTheStart(t *testing.T) {
	id := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	_, err := recipe.Settle(recipe.StartInput{SuggestInput: recipe.SuggestInput{DeploymentID: &id}}, recipe.SuggestResult{})
	require.ErrorContains(t, err, "recipe_update_bad-request: no combination")
	_, err = recipe.Settle(recipe.StartInput{}, recipe.SuggestResult{})
	require.ErrorContains(t, err, "recipe_create_bad-request: no combination")
}

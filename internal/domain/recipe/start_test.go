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
			ID:            entity.NewFieldID[recipeentity.ConfigurationKind](uuid.Must(uuid.NewV7())),
			Configuration: recipe.Configuration{Name: name, Settings: &recipe.SessionSettings{Tag: &name}},
		}
	}
	got := recipe.SuggestResult{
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

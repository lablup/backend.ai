package recipe_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func TestSuggestTellsUnsupportedBeforeTheCondition(t *testing.T) {
	r := recipe.SuggestionRequest{
		Groups:         []recipe.SuggestionGroup{group(1, "g", gpu(1, "H100", 80), gpu(2, "A100", 80))},
		Configurations: []recipe.SuggestionConfiguration{named("a", 1, model(1))},
		Unsupported:    []recipe.UnsupportedDevice{{DeviceModelID: model(2), Reason: "no"}},
	}
	fitAll(&r, fitNow())
	got := suggest(t, r)
	want := []recipe.ExclusionType{recipe.ExcludedUnsupported, recipe.ExcludedNotNamed}
	if excluded := reasons(got, "a", model(2)); !slices.Equal(excluded, want) {
		t.Errorf("reasons %v, want %v", excluded, want)
	}
}

func TestSuggestRejectsACombinationWithoutAFit(t *testing.T) {
	r := recipe.SuggestionRequest{
		Groups:         []recipe.SuggestionGroup{group(1, "g", gpu(1, "H100", 80))},
		Configurations: []recipe.SuggestionConfiguration{named("a", 1, model(1))},
	}
	if _, err := recipe.Suggest(r); err == nil {
		t.Error("a combination without a fit is accepted")
	}
	fitAll(&r, recipe.Fit{Placement: recipe.PlacementNow})
	if _, err := recipe.Suggest(r); err == nil {
		t.Error("a fit without a limit result is accepted")
	}
	// A configuration that cannot start for another reason needs none.
	r.Fits, r.Configurations[0].DeletedReferences = nil, []string{"imageId"}
	if _, err := recipe.Suggest(r); err != nil {
		t.Errorf("an excluded combination asks for a fit: %v", err)
	}
}

func TestSuggestAsksNoFitOfAnExcludedCombination(t *testing.T) {
	r := recipe.SuggestionRequest{
		Groups:         []recipe.SuggestionGroup{group(1, "g", gpu(1, "H100", 80), gpu(2, "L4", 24))},
		Configurations: []recipe.SuggestionConfiguration{generic("generic", 1, "40g")},
		Unsupported:    []recipe.UnsupportedDevice{{DeviceModelID: model(1), Reason: "no"}},
	}
	got := suggest(t, r)
	for device, want := range map[byte]recipe.ExclusionType{1: recipe.ExcludedUnsupported, 2: recipe.ExcludedMemory} {
		if excluded := reasons(got, "generic", model(device)); !slices.Equal(excluded, []recipe.ExclusionType{want}) {
			t.Errorf("reasons of device %d %v, want %v", device, excluded, want)
		}
	}
}

// Verified comes before the start, and the start before the order of the configuration.
func TestSuggestOrderTellsVerifiedFromStartNow(t *testing.T) {
	r := recipe.SuggestionRequest{
		Groups: []recipe.SuggestionGroup{group(1, "g", gpu(1, "H100", 80))},
		Configurations: []recipe.SuggestionConfiguration{
			named("unverified-wait", 1, model(1)), named("unverified-now", 2, model(1)),
			named("verified-wait", 3, model(1)), named("verified-now", 4, model(1)),
		},
		Verified: map[recipe.SupportKey]bool{
			{Configuration: "verified-wait", DeviceModelID: model(1)}: true,
			{Configuration: "verified-now", DeviceModelID: model(1)}:  true,
		},
	}
	fitAll(&r, fitNow())
	for _, name := range []string{"unverified-wait", "verified-wait"} {
		key := recipe.Combination{ResourceGroupID: r.Groups[0].ID, Configuration: name, DeviceModelID: model(1)}
		r.Fits[key] = recipe.Fit{Placement: recipe.PlacementWait, Limit: recipe.LimitWithin}
	}
	want := []string{"verified-now", "verified-wait", "unverified-now", "unverified-wait"}
	if got := names(suggest(t, r)); !slices.Equal(got, want) {
		t.Errorf("suggested %v, want %v", got, want)
	}
}

func TestSuggestCountsEveryCombinationOnce(t *testing.T) {
	r := example()
	got := suggest(t, r)
	seen := map[recipe.Combination]int{}
	for _, s := range got.Suggested {
		seen[s.Combination]++
	}
	for _, e := range got.Excluded {
		seen[e.Combination]++
	}
	for _, g := range r.Groups {
		for _, c := range r.Configurations {
			for _, d := range g.Devices {
				key := recipe.Combination{ResourceGroupID: g.ID, Configuration: c.Name, DeviceModelID: d.ModelID}
				if seen[key] != 1 {
					t.Errorf("combination %+v is told %d times", key, seen[key])
				}
			}
		}
	}
	if want := len(r.Groups) * len(r.Configurations); len(seen) != want {
		t.Errorf("%d combinations, want %d", len(seen), want)
	}
}

func TestSuggestTakesADeviceWithTheMinimumMemory(t *testing.T) {
	r := recipe.SuggestionRequest{
		Groups:         []recipe.SuggestionGroup{group(1, "g", gpu(1, "L40S", 48))},
		Configurations: []recipe.SuggestionConfiguration{generic("generic", 1, "48g")},
	}
	fitAll(&r, fitNow())
	if got := names(suggest(t, r)); !slices.Equal(got, []string{"generic"}) {
		t.Errorf("suggested %v, want the device of exactly the minimum memory", got)
	}
}

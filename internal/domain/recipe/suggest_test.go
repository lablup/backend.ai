package recipe_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

const gib = 1 << 30

func model(n byte) devicemodelentity.DeviceModelID {
	return entity.NewID[devicemodelentity.Kind](uuid.UUID{15: n})
}

func gpu(n byte, name string, memory int64) recipe.SuggestionDevice {
	return recipe.SuggestionDevice{ModelID: model(n), Name: name, Memory: memory * gib}
}

func group(n byte, name string, devices ...recipe.SuggestionDevice) recipe.SuggestionGroup {
	return recipe.SuggestionGroup{ID: entity.NewID[entity.ResourceGroupKind](uuid.UUID{15: n}), Name: name, Devices: devices}
}

func named(name string, order int32, models ...devicemodelentity.DeviceModelID) recipe.SuggestionConfiguration {
	return recipe.SuggestionConfiguration{Name: name, Order: order, Condition: recipe.DeviceCondition{
		Type: recipe.ConditionNamed, DeviceModelIDs: models,
	}}
}

func generic(name string, order int32, minMemory string) recipe.SuggestionConfiguration {
	return recipe.SuggestionConfiguration{Name: name, Order: order, Condition: recipe.DeviceCondition{
		Type: recipe.ConditionGeneric, MinMemory: &recipe.Size{Expr: minMemory},
	}}
}

// breakImage makes the image of every combination of the configuration unusable.
func breakImage(r *recipe.SuggestionRequest, configuration string) {
	for key, fit := range r.Fits {
		if key.Configuration == configuration {
			fit.ImageUnusable = true
			r.Fits[key] = fit
		}
	}
}

// fitAll gives every combination of the request the same fit.
func fitAll(r *recipe.SuggestionRequest, fit recipe.Fit) {
	r.Fits = map[recipe.Combination]recipe.Fit{}
	for _, g := range r.Groups {
		for _, c := range r.Configurations {
			key := recipe.Combination{ResourceGroupID: g.ID, Configuration: c.Name}
			r.Fits[key] = fit
			for _, d := range g.Devices {
				key.DeviceModelID = d.ModelID
				r.Fits[key] = fit
			}
		}
	}
}

func fitNow() recipe.Fit {
	return recipe.Fit{Placement: recipe.PlacementNow, Limit: recipe.LimitWithin}
}

func suggest(t *testing.T, r recipe.SuggestionRequest) recipe.Suggestions {
	t.Helper()
	got, err := recipe.Suggest(r)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func names(got recipe.Suggestions) []string {
	var out []string
	for _, s := range got.Suggested {
		out = append(out, s.Configuration)
	}
	return out
}

// reasons returns the reason types of the exclusions of the configuration on the device.
func reasons(got recipe.Suggestions, configuration string, id devicemodelentity.DeviceModelID) []recipe.ExclusionType {
	var out []recipe.ExclusionType
	for _, e := range got.Excluded {
		if e.Configuration == configuration && e.DeviceModelID == id {
			for _, r := range e.Reasons {
				out = append(out, r.Type)
			}
		}
	}
	return out
}

// example is the example of BEP-1106.
func example() recipe.SuggestionRequest {
	r := recipe.SuggestionRequest{
		Groups: []recipe.SuggestionGroup{
			group(1, "gpu-h100", gpu(1, "H100", 80)),
			group(2, "gpu-a100", gpu(2, "A100", 80)),
			group(3, "gpu-shared", gpu(3, "L40S", 48)),
			group(4, "edge", gpu(4, "T4", 16)),
		},
		Configurations: []recipe.SuggestionConfiguration{
			named("fp8", 1, model(1)), named("fp16", 2, model(2)), generic("generic", 3, "40g"),
		},
		Verified: map[recipe.SupportKey]bool{
			{Configuration: "fp8", DeviceModelID: model(1)}:  true,
			{Configuration: "fp16", DeviceModelID: model(2)}: true,
		},
	}
	fitAll(&r, fitNow())
	a100 := recipe.Combination{ResourceGroupID: r.Groups[1].ID, Configuration: "fp16", DeviceModelID: model(2)}
	r.Fits[a100] = recipe.Fit{Placement: recipe.PlacementWait, Limit: recipe.LimitWithin}
	return r
}

func TestSuggestExample(t *testing.T) {
	got := suggest(t, example())
	if want := []string{"fp8", "fp16", "generic"}; !slices.Equal(names(got), want) {
		t.Fatalf("suggested %v, want %v", names(got), want)
	}
	if want := []recipe.WaitType{recipe.WaitResources}; !slices.Equal(got.Suggested[1].Waits, want) {
		t.Errorf("waits of A100 %v, want %v", got.Suggested[1].Waits, want)
	}
	want := []recipe.ExclusionType{recipe.ExcludedMemory}
	if excluded := reasons(got, "generic", model(4)); !slices.Equal(excluded, want) {
		t.Errorf("reasons of T4 %v, want %v", excluded, want)
	}
}

func TestSuggestSameOrderForShuffledRequest(t *testing.T) {
	r := example()
	r.Groups = append(r.Groups, group(5, "gpu-h100-b", gpu(1, "H100", 80)))
	fitAll(&r, fitNow())
	want := suggest(t, r)
	slices.Reverse(r.Groups)
	slices.Reverse(r.Configurations)
	if got := suggest(t, r); !reflect.DeepEqual(got, want) {
		t.Errorf("shuffled %+v, want %+v", got, want)
	}
}

func TestSuggestDefaultGroupFirst(t *testing.T) {
	r := recipe.SuggestionRequest{
		Groups: []recipe.SuggestionGroup{
			group(1, "a", gpu(1, "H100", 80)), group(2, "b", gpu(1, "H100", 80)),
		},
		Configurations: []recipe.SuggestionConfiguration{named("fp8", 1, model(1))},
	}
	r.Groups[1].Default = true
	fitAll(&r, fitNow())
	if got := suggest(t, r); got.Suggested[0].ResourceGroupID != r.Groups[1].ID {
		t.Errorf("first group %v, want the default one", got.Suggested[0].ResourceGroupID)
	}
}

func TestSuggestNamedOverGeneric(t *testing.T) {
	for name, test := range map[string]struct {
		unusable  bool
		suggested []string
	}{
		"named configuration":          {suggested: []string{"fp16"}},
		"named configuration excluded": {unusable: true},
	} {
		r := recipe.SuggestionRequest{
			Groups: []recipe.SuggestionGroup{group(1, "a", gpu(2, "A100", 80))},
			Configurations: []recipe.SuggestionConfiguration{
				named("fp16", 1, model(2)), generic("generic", 2, "40g"),
			},
		}
		fitAll(&r, fitNow())
		if test.unusable {
			breakImage(&r, "fp16")
		}
		got := suggest(t, r)
		if !slices.Equal(names(got), test.suggested) {
			t.Errorf("%s: suggested %v, want %v", name, names(got), test.suggested)
		}
		want := []recipe.ExclusionType{recipe.ExcludedNamedElsewhere}
		if excluded := reasons(got, "generic", model(2)); !slices.Equal(excluded, want) {
			t.Errorf("%s: reasons of generic %v, want %v", name, excluded, want)
		}
	}
}

func TestSuggestExclusionAndWait(t *testing.T) {
	fit := func(p recipe.Placement, l recipe.Limit) func(*recipe.SuggestionRequest) {
		return func(r *recipe.SuggestionRequest) { fitAll(r, recipe.Fit{Placement: p, Limit: l}) }
	}
	for name, test := range map[string]struct {
		change   func(*recipe.SuggestionRequest)
		excluded []recipe.ExclusionType
		waits    []recipe.WaitType
	}{
		"free devices short": {
			change: fit(recipe.PlacementWait, recipe.LimitWithin),
			waits:  []recipe.WaitType{recipe.WaitResources},
		},
		"remaining limit short": {
			change: fit(recipe.PlacementNow, recipe.LimitShort),
			waits:  []recipe.WaitType{recipe.WaitLimit},
		},
		"over a node": {
			change:   fit(recipe.PlacementOverNode, recipe.LimitWithin),
			excluded: []recipe.ExclusionType{recipe.ExcludedOverNode},
		},
		"over a limit": {
			change:   fit(recipe.PlacementNow, recipe.LimitOver),
			excluded: []recipe.ExclusionType{recipe.ExcludedOverLimit},
		},
		"unsupported": {
			change: func(r *recipe.SuggestionRequest) {
				r.Unsupported = []recipe.UnsupportedDevice{{DeviceModelID: model(1), Reason: "no FP8"}}
			},
			excluded: []recipe.ExclusionType{recipe.ExcludedUnsupported},
		},
		"unusable image and deleted reference": {
			change: func(r *recipe.SuggestionRequest) {
				breakImage(r, "generic")
				r.Configurations[0].DeletedReferences = []string{"initialRevision.imageId"}
			},
			excluded: []recipe.ExclusionType{recipe.ExcludedImage, recipe.ExcludedDeletedReference},
		},
	} {
		r := recipe.SuggestionRequest{
			Groups:         []recipe.SuggestionGroup{group(1, "a", gpu(1, "H100", 80))},
			Configurations: []recipe.SuggestionConfiguration{generic("generic", 1, "40g")},
		}
		fitAll(&r, fitNow())
		test.change(&r)
		got := suggest(t, r)
		if excluded := reasons(got, "generic", model(1)); !slices.Equal(excluded, test.excluded) {
			t.Errorf("%s: excluded %v, want %v", name, excluded, test.excluded)
		}
		var waits []recipe.WaitType
		for _, s := range got.Suggested {
			waits = append(waits, s.Waits...)
		}
		if !slices.Equal(waits, test.waits) || len(got.Suggested)+len(got.Excluded) != 1 {
			t.Errorf("%s: waits %v, want %v (%+v)", name, waits, test.waits, got)
		}
	}
}

func TestSuggestNoDevice(t *testing.T) {
	r := recipe.SuggestionRequest{
		Groups: []recipe.SuggestionGroup{
			group(1, "a", recipe.SuggestionDevice{Name: "unknown", Memory: 80 * gib}),
		},
		Configurations: []recipe.SuggestionConfiguration{
			named("fp8", 1, model(1)), generic("generic", 2, "40g"),
		},
	}
	fitAll(&r, fitNow())
	got := suggest(t, r)
	if len(got.Suggested) != 0 {
		t.Errorf("suggested %+v", got.Suggested)
	}
	none := devicemodelentity.DeviceModelID{}
	for configuration, want := range map[string][]recipe.ExclusionType{
		"fp8":     {recipe.ExcludedNoDevice, recipe.ExcludedNoDeviceModel},
		"generic": {recipe.ExcludedNoDeviceModel},
	} {
		if excluded := reasons(got, configuration, none); !slices.Equal(excluded, want) {
			t.Errorf("reasons of %s %v, want %v", configuration, excluded, want)
		}
	}
}

func TestSuggestInputsToChoose(t *testing.T) {
	r := recipe.SuggestionRequest{
		Groups:         []recipe.SuggestionGroup{group(1, "a", gpu(1, "H100", 80))},
		Configurations: []recipe.SuggestionConfiguration{named("fp8", 1, model(1))},
	}
	r.Configurations[0].EmptyInputs = []string{"token"}
	r.Configurations[0].UnreadableInputs = []string{"model"}
	fitAll(&r, fitNow())
	got := suggest(t, r)
	want := []string{"model", "token"}
	if len(got.Suggested) != 1 || !slices.Equal(got.Suggested[0].InputsToChoose, want) {
		t.Errorf("got %+v", got)
	}
}

func TestSuggestCPU(t *testing.T) {
	r := recipe.SuggestionRequest{
		Groups: []recipe.SuggestionGroup{group(1, "a", gpu(1, "H100", 80)), group(2, "b")},
		Configurations: []recipe.SuggestionConfiguration{
			{Name: "cpu", Order: 1, Condition: recipe.DeviceCondition{Type: recipe.ConditionCPU}},
		},
		Verified: map[recipe.SupportKey]bool{{Configuration: "cpu"}: true},
	}
	fitAll(&r, fitNow())
	got := suggest(t, r)
	if len(got.Suggested) != 2 || len(got.Excluded) != 0 {
		t.Fatalf("got %+v", got)
	}
	for i, s := range got.Suggested {
		want := recipe.Combination{ResourceGroupID: r.Groups[i].ID, Configuration: "cpu"}
		if s.Combination != want || !s.Verified || len(s.Waits) != 0 {
			t.Errorf("suggestion %d: %+v", i, s)
		}
	}
}

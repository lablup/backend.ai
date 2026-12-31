package recipe_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// A list of ingress frontends of a request, an empty one too, leaves that of the recipe out of
// what a suggestion judges and of what a create takes.
func TestEffectiveAndMergedSettingsLeaveOutTheRecipeListForARequestList(t *testing.T) {
	const kind = recipe.KindDeployment
	common := `{"ingressFrontends":[{"targetPort":9000,"ingressGatewayGroupId":"0192a1b2-0000-7000-8000-000000000001"}]}`
	for name, listed := range map[string]bool{"with a list": true, "with no list": false} {
		t.Run(name, func(t *testing.T) {
			in := recipe.MergeInput{
				Common: parse(t, kind, common), Configuration: parse(t, kind, `{}`),
				Request: request(t, kind, `{}`), ListsFrontends: listed,
			}
			effective, err := recipe.EffectiveSettings(in)
			if err != nil {
				t.Fatal(err)
			}
			merged, err := recipe.Merge(in)
			if err != nil {
				t.Fatal(err)
			}
			for what, settings := range map[string]recipe.Settings{"effective": effective.Settings, "merged": merged.Settings} {
				if list := settings.(*recipe.DeploymentSettings).IngressFrontends; (list == nil) != listed {
					t.Errorf("%s list = %v with a list %v", what, list, listed)
				}
			}
		})
	}
}

// The list of a configuration replaces the common one as a whole, an empty one too.
func TestTheListOfAConfigurationReplacesTheCommonOne(t *testing.T) {
	const kind = recipe.KindModelDeployment
	common := `{"ingressFrontends":[{"targetPort":9000,"ingressGatewayGroupId":"0192a1b2-0000-7000-8000-000000000001"}]}`
	for configuration, want := range map[string]int{`{}`: 1, `{"ingressFrontends":[]}`: 0} {
		merged, err := recipe.Merge(recipe.MergeInput{Common: parse(t, kind, common), Configuration: parse(t, kind, configuration)})
		if err != nil {
			t.Fatal(err)
		}
		list := merged.Settings.(*recipe.ModelDeploymentSettings).IngressFrontends
		if list == nil || len(list) != want {
			t.Errorf("list over %s = %v, want %d items", configuration, list, want)
		}
	}
}

// A group taken out of the settings is put back at its path, and a deleted one is told and left
// out of what a deployment takes.
func TestTheGroupOfAFrontendIsAReference(t *testing.T) {
	const kind = recipe.KindDeployment
	bare, refs := recipe.Split(parse(t, kind, `{"ingressFrontends":[{"ingressGatewayGroupId":"0192a1b2-0000-7000-8000-000000000001"}]}`))
	if len(refs) != 1 || refs[0].Path != "ingressFrontends.0.ingressGatewayGroupId" || refs[0].Kind != recipe.ReferenceIngressGatewayGroup {
		t.Fatalf("references = %v", refs)
	}
	refs[0].Reference = recipe.DeletedReference()
	joined, err := recipe.Join(bare, refs)
	if err != nil {
		t.Fatal(err)
	}
	effective, err := recipe.EffectiveSettings(recipe.MergeInput{Common: joined, Configuration: parse(t, kind, `{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(effective.DeletedReferences, []string{"ingressFrontends.0.ingressGatewayGroupId"}) {
		t.Errorf("deleted = %v", effective.DeletedReferences)
	}
	if got := effective.Settings.(*recipe.DeploymentSettings).Frontends(); got == nil || len(got) != 0 {
		t.Errorf("frontends = %v", got)
	}
	if _, err := recipe.Merge(recipe.MergeInput{Common: joined, Configuration: parse(t, kind, `{}`)}); err == nil {
		t.Error("a create takes a deleted group")
	}
}

func TestParseRefusesWhatAnIngressFrontendDoesNotTake(t *testing.T) {
	group := `"ingressGatewayGroupId":"0192a1b2-0000-7000-8000-000000000001"`
	for _, raw := range []string{
		`{"routePort":9000}`,
		`{"ingressFrontends":[{` + group + `,"subdomain":"a"}]}`,
		`{"ingressFrontends":[{` + group + `,"port":443}]}`,
		`{"ingressFrontends":[{` + group + `,"portEnforcement":"STRICT"}]}`,
		`{"ingressFrontends":[{"targetPort":9000}]}`,
		`{"ingressFrontends":[{` + group + `,"targetPort":0}]}`,
		`{"ingressFrontends":[{` + group + `},{` + group + `}]}`,
	} {
		for _, kind := range []recipe.Kind{recipe.KindDeployment, recipe.KindModelDeployment} {
			if _, err := recipe.Parse(kind, []byte(raw)); !errors.Is(err, errcode.InvalidInput) {
				t.Errorf("%s %s = %v", kind, raw, err)
			}
		}
	}
}

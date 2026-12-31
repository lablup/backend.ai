package recipe_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/recipe"
)

func TestMergeNamesTheChangedFields(t *testing.T) {
	const session, model = recipe.KindSession, recipe.KindModelDeployment
	unnamed := `"mounts":[{"mountPermission":"READ_ONLY"}]`
	main := func(extra string) string { return `[{"role":"main",` + extra + `},{"role":"sub"}]` }
	definition := func(n string) string {
		return `{"initialRevision":{"modelDefinition":{"seed":` + n + `}}}`
	}
	for _, tc := range []struct {
		name            string
		kind            recipe.Kind
		common, request string
		changed         []string
	}{
		{
			name: "a mount with no destination the request does not write", kind: session,
			common:  `{"kernelGroups":` + main(unnamed) + `}`,
			request: `{"kernelGroups":` + main(unnamed) + `}`,
		},
		{
			name: "a group that holds another value than the top one", kind: session,
			common:  `{"kernelGroups":` + main(environ("A", "1")) + `,` + environ("B", "2") + `}`,
			request: `{"kernelGroups":` + main(environ("A", "1", "B", "7")) + `,` + environ("B", "9") + `}`,
			changed: []string{"environ.B", "kernelGroups"},
		},
		{
			name: "integers beyond the precision of a float", kind: model,
			common:  definition("9007199254740992"),
			request: definition("9007199254740993"),
			changed: []string{"initialRevision.modelDefinition"},
		},
		{
			name: "a number written another way, as jsonb gives it back", kind: model,
			common:  definition("1e21"),
			request: definition("1000000000000000000000"),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := recipe.Merge(recipe.MergeInput{Common: parse(t, tc.kind, tc.common), Request: request(t, tc.kind, tc.request)})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.Changed, tc.changed) {
				t.Errorf("changed = %v, want %v", got.Changed, tc.changed)
			}
		})
	}
}

// A request that lists ingress frontends leaves out the route port of the recipe and names it
// changed.
func TestMergeNamesTheRoutePortAListLeavesOut(t *testing.T) {
	const kind = recipe.KindDeployment
	for name, tc := range map[string]struct {
		common, configuration string
		changed               []string
	}{
		"of the common settings": {`{"routePort":9000,"replicaCount":1}`, `{}`, []string{"replicaCount", "routePort"}},
		"of the configuration":   {`{"replicaCount":1}`, `{"routePort":9000}`, []string{"replicaCount", "routePort"}},
		"with no route port":     {`{"replicaCount":1}`, `{}`, []string{"replicaCount"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := recipe.Merge(recipe.MergeInput{
				Common: parse(t, kind, tc.common), Configuration: parse(t, kind, tc.configuration),
				Request: request(t, kind, `{"replicaCount":2}`), ListsFrontends: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.Changed, tc.changed) {
				t.Errorf("changed = %v, want %v", got.Changed, tc.changed)
			}
			if port := got.Settings.(*recipe.DeploymentSettings).RoutePort; port != nil {
				t.Errorf("route port = %d, want none", *port)
			}
		})
	}
}

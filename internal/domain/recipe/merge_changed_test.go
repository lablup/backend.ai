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

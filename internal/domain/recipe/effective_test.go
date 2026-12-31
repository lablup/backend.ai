package recipe_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// A list of ingress frontends, an empty one too, leaves the route port of the recipe out of what a
// suggestion judges and of what a create takes.
func TestEffectiveAndMergedSettingsLeaveOutTheRoutePortOfAList(t *testing.T) {
	const kind = recipe.KindDeployment
	for name, listed := range map[string]bool{"with a list": true, "with no list": false} {
		t.Run(name, func(t *testing.T) {
			in := recipe.MergeInput{
				Common: parse(t, kind, `{"routePort":9000}`), Configuration: parse(t, kind, `{}`),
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
				if port := settings.(*recipe.DeploymentSettings).RoutePort; (port == nil) != listed {
					t.Errorf("%s route port = %v with a list %v", what, port, listed)
				}
			}
		})
	}
}

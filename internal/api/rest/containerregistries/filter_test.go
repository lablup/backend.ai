package containerregistriesrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/containerregistries/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestGlobalFilterConvertsTheSettingsAndTheNamespaces(t *testing.T) {
	name, yes := "library", true
	var settings gen.JSON = map[string]any{"region": "us-east-1"}
	got, err := globalFilter(gen.AdminContainerRegistryFilter{
		Settings: &settings,
		Namespaces: &gen.ContainerRegistryNamespaceRelationFilter{
			Some:   &gen.ContainerRegistryNamespaceFilter{Namespace: &gen.StringFilter{Equals: &name}},
			Exists: &yes,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Settings) != 1 || got.Settings[0].Key != "region" {
		t.Errorf("settings = %+v, want the region", got.Settings)
	}
	if got.Namespaces == nil || got.Namespaces.Some == nil || *got.Namespaces.Some.Namespace.Equals != name || got.Namespaces.Exists == nil || !*got.Namespaces.Exists {
		t.Errorf("namespaces = %+v", got.Namespaces)
	}
}

func TestGlobalFilterRejectsASettingsValueThatIsNotAScalar(t *testing.T) {
	var settings gen.JSON = map[string]any{"region": []string{"x"}}
	_, err := globalFilter(gen.AdminContainerRegistryFilter{Settings: &settings})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Fatalf("kind = %v (%v), want InvalidInput", k, err)
	}
}

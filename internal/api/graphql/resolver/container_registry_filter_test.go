package resolver

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestContainerRegistryFilterConvertsTheSettingsAndTheNamespaces(t *testing.T) {
	name, yes := "library", true
	got, err := adminContainerRegistryFilter(gen.AdminContainerRegistryFilter{
		Settings: map[string]any{"region": "us-east-1"},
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

func TestContainerRegistryFilterRejectsASettingsValueThatIsNotAScalar(t *testing.T) {
	_, err := adminContainerRegistryFilter(gen.AdminContainerRegistryFilter{Settings: map[string]any{"region": []string{"x"}}})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Fatalf("kind = %v (%v), want InvalidInput", k, err)
	}
}

func TestNamespaceFilterConvertsTheImagesAndTheProjects(t *testing.T) {
	name, id, yes := "ubuntu", uuid.Must(uuid.NewV7()), true
	got, err := adminContainerRegistryNamespaceFilter(gen.AdminContainerRegistryNamespaceFilter{
		Images: &gen.ImageRelationFilter{
			Every: &gen.ImageFilter{Name: &gen.StringFilter{Equals: &name}, Customized: &yes},
		},
		Projects: &gen.ProjectContainerRegistryRelationFilter{
			None: &gen.ProjectContainerRegistryFilter{ProjectID: &gen.UUIDFilter{Equals: &id}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Images == nil || got.Images.Every == nil || *got.Images.Every.Name.Equals != name || !*got.Images.Every.Customized {
		t.Errorf("images = %+v", got.Images)
	}
	if got.Projects == nil || got.Projects.None == nil || *got.Projects.None.ProjectID.Equals != id {
		t.Errorf("projects = %+v", got.Projects)
	}
}

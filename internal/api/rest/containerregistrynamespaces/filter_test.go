package containerregistrynamespacesrest

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/rest/containerregistrynamespaces/gen"
)

func TestGlobalFilterConvertsTheImagesAndTheProjects(t *testing.T) {
	name, id, yes := "ubuntu", uuid.Must(uuid.NewV7()), true
	got, err := globalFilter(gen.AdminContainerRegistryNamespaceFilter{
		Images: &gen.ImageRelationFilter{
			Every: &gen.ImageFilter{Name: &gen.StringFilter{Equals: &name}, Customized: &yes},
		},
		Projects: &gen.ProjectContainerRegistryRelationFilter{
			None: &gen.ProjectContainerRegistryFilter{ProjectId: &gen.UUIDFilter{Equals: &id}},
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

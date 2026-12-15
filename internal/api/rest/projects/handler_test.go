package projectsrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/projects/gen"
	"github.com/lablup/backend.ai/internal/domain/project"
)

func TestResponseTypeIsAMemberOfTheEnum(t *testing.T) {
	for _, k := range []project.Kind{project.KindGeneral, project.KindModelStore, project.KindPersonal} {
		got := response(project.Project{Type: k}).Type
		if !got.Valid() {
			t.Errorf("type of %q = %q, not a member of the enum", k, got)
		}
	}
}

func TestTypeFilterNamesTheKindOfTheDomain(t *testing.T) {
	model := gen.ProjectType("model_store")
	f, err := baseFilter(gen.AdminProjectFilter{Type: &gen.ProjectTypeEnumFilter{Equals: &model}})
	if err != nil {
		t.Fatal(err)
	}
	if f.Type == nil || f.Type.Equals == nil || *f.Type.Equals != project.KindModelStore {
		t.Fatalf("filter = %+v, want the kind model-store", f.Type)
	}
}

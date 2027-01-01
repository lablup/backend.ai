package projectsrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/projects/gen"
	"github.com/lablup/backend.ai/internal/domain/project"
)

func TestCreateInputConvertsTheType(t *testing.T) {
	for in, want := range map[gen.ProjectType]project.Kind{
		"general":     project.KindGeneral,
		"model_store": project.KindModelStore,
		"personal":    project.KindPersonal,
	} {
		if got := createInput(gen.CreateProjectInput{Type: &in}).Type; got != want {
			t.Errorf("%s: type = %q, want %q", in, got, want)
		}
	}
	if got := createInput(gen.CreateProjectInput{}).Type; got != "" {
		t.Errorf("left out: type = %q, want empty", got)
	}
}

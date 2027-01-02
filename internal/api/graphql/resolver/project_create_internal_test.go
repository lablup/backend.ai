package resolver

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/project"
)

func TestProjectCreateInputConvertsTheType(t *testing.T) {
	for in, want := range map[gen.ProjectType]project.Kind{
		"GENERAL":     project.KindGeneral,
		"MODEL_STORE": project.KindModelStore,
		"PERSONAL":    project.KindPersonal,
	} {
		if got := projectCreateInput(gen.CreateProjectInput{Type: &in}).Type; got == nil || *got != want {
			t.Errorf("%s: type = %v, want %q", in, got, want)
		}
	}
	if got := projectCreateInput(gen.CreateProjectInput{}).Type; got != nil {
		t.Errorf("left out: type = %q, want nil", *got)
	}
}

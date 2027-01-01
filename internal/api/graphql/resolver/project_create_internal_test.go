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
		if got := projectCreateInput(gen.CreateProjectInput{Type: &in}).Type; got != want {
			t.Errorf("%s: type = %q, want %q", in, got, want)
		}
	}
	if got := projectCreateInput(gen.CreateProjectInput{}).Type; got != "" {
		t.Errorf("left out: type = %q, want empty", got)
	}
}

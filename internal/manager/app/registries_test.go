package app_test

import (
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/manager/app"
)

func listedNames(r *entityext.Registry[containerregistry.Spec], all bool) []string {
	var out []string
	for _, d := range r.List(all) {
		out = append(out, string(d.Name))
	}
	return out
}

// Start registers the container registry entity extensions and loads their enabled states
// before the server answers: a type an operator disabled is left out of the list of a user and
// shown, disabled, in the list of a superadmin.
func TestStartLoadsTheContainerRegistryExtensionStates(t *testing.T) {
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO entity_extensions (kind, name, enabled) VALUES ('container_registry', 'ocp', false), ('container_registry', 'harbor', true), ('other_kind', 'docker', false)`); err != nil {
		t.Fatal(err)
	}
	s, err := app.New(t.Context(), completedAt(t, dbtest.URL(t, pool)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Stop(t.Context()) }()
	if app.ContainerRegistryExtensions(s) != nil {
		t.Error("the registry exists before Start")
	}
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	r := app.ContainerRegistryExtensions(s)
	if r == nil {
		t.Fatal("the registry is nil after Start")
	}
	all := []string{"docker", "ecr", "ecr-public", "github", "gitlab", "harbor", "harbor2", "local", "ocp"}
	if got := listedNames(r, true); !slices.Equal(got, all) {
		t.Errorf("list of a superadmin = %v, want %v", got, all)
	}
	want := slices.DeleteFunc(slices.Clone(all), func(n string) bool { return n == "ocp" })
	if got := listedNames(r, false); !slices.Equal(got, want) {
		t.Errorf("list of a user = %v, want %v", got, want)
	}
	if r.Enabled(containerregistry.NameOCP) {
		t.Error("ocp is enabled, its state is disabled")
	}
	if !r.Enabled(containerregistry.NameDocker) || !r.Enabled(containerregistry.NameHarbor) {
		t.Error("docker (state of another kind) or harbor (enabled state) is disabled")
	}
}

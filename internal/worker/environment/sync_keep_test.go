package environment_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// flakyFactory builds a fake environment until failing is set.
type flakyFactory struct {
	inner   environment.FakeFactory
	failing *bool
}

func (f flakyFactory) Kind() executionenvironment.Kind { return f.inner.Kind() }

func (f flakyFactory) Build(ctx context.Context, reg executionenvironment.Registration) (environment.Environment, error) {
	if *f.failing {
		return nil, errors.New("build failed")
	}
	return f.inner.Build(ctx, reg)
}

func TestAnEnvironmentThatCannotBeLoadedOrBuiltKeepsItsRuntimeAndOnlyARemovalClosesIt(t *testing.T) {
	failing := false
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 2}, nil, flakyFactory{failing: &failing})
	if err != nil {
		t.Fatal(err)
	}
	id := newID()
	row := registration(id, "env-a", entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())))
	row.UpdatedAt = time.Unix(100, 0)
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{row}); err != nil {
		t.Fatal(err)
	}
	built, _ := reg.Lookup(id)

	unavailable := row
	unavailable.UpdatedAt = time.Unix(200, 0)
	unavailable.Unavailable = "the credential does not decrypt"
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{unavailable}); err == nil {
		t.Fatal("a row that cannot be loaded was not reported")
	}
	if now, ok := reg.Lookup(id); !ok || now.Env != built.Env {
		t.Fatal("a row that cannot be loaded replaced or dropped the runtime")
	}

	failing = true
	changed := row
	changed.UpdatedAt = time.Unix(300, 0)
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{changed}); err == nil {
		t.Fatal("a build that failed was not reported")
	}
	if now, ok := reg.Lookup(id); !ok || now.Env != built.Env {
		t.Fatal("a build that failed dropped the runtime")
	}

	if err := reg.Sync(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Lookup(id); ok {
		t.Fatal("a removed environment is still registered")
	}
}

func TestAChangedResourceGroupBuildsTheEnvironmentAgain(t *testing.T) {
	reg, err := environment.NewRegistry(environment.Options{Concurrency: 2}, nil, environment.FakeFactory{})
	if err != nil {
		t.Fatal(err)
	}
	id := newID()
	row := registration(id, "env-a", entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())))
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{row}); err != nil {
		t.Fatal(err)
	}
	built, _ := reg.Lookup(id)
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{row}); err != nil {
		t.Fatal(err)
	}
	if now, _ := reg.Lookup(id); now.Env != built.Env {
		t.Fatal("an unchanged row built the environment again")
	}
	row.ClusterGroupID = nil
	if err := reg.Sync(t.Context(), []executionenvironment.Registration{row}); err != nil {
		t.Fatal(err)
	}
	if now, _ := reg.Lookup(id); now.Env == built.Env || now.Registration.ClusterGroupID != nil {
		t.Fatal("the environment kept the resource group that left it")
	}
}

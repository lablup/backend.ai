package app_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/worker/app"
)

func TestTheEnvironmentFlagsEnableTheEnvironmentsWithOrWithoutTheFake(t *testing.T) {
	o, err := app.ParseOptions(nil)
	if err != nil || o.Environments != nil {
		t.Fatalf("no flag: %+v, %v, want no environments", o.Environments, err)
	}
	o, err = app.ParseOptions([]string{"-environments"})
	if err != nil || o.Environments == nil || o.Environments.AllowFake || o.Environments.Default != nil {
		t.Fatalf("-environments: %+v, %v, want the registered environments only, with no default", o.Environments, err)
	}
	o, err = app.ParseOptions([]string{"-environments", "-environments-allow-fake"})
	if err != nil || o.Environments == nil || !o.Environments.AllowFake || o.Environments.Default == nil {
		t.Fatalf("with the fake: %+v, %v, want the fake kind and a default", o.Environments, err)
	}
	if _, err := app.ParseOptions([]string{"-environments-allow-fake"}); err == nil {
		t.Fatal("-environments-allow-fake without -environments must be rejected")
	}
}

package app_test

import (
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/worker/app"
)

func TestTheEnvironmentFlagsEnableTheEnvironmentsWithOrWithoutTheFake(t *testing.T) {
	t.Parallel()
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

func TestTheIntervalFlagsSetTheIntervalsAndTheEnvironmentIntervalsNeedTheEnvironments(t *testing.T) {
	t.Parallel()
	o, err := app.ParseOptions([]string{"-poll-interval", "2s", "-acquire-delay", "50ms", "-environments", "-environments-sync-interval", "3s", "-environments-node-interval", "4s"})
	if err != nil {
		t.Fatal(err)
	}
	if o.Machine.PollInterval != 2*time.Second || o.AcquireDelay != 50*time.Millisecond {
		t.Errorf("poll %s, acquire %s, want 2s and 50ms", o.Machine.PollInterval, o.AcquireDelay)
	}
	if o.Environments == nil || o.Environments.SyncInterval != 3*time.Second || o.Environments.NodeInterval != 4*time.Second {
		t.Errorf("environments %+v, want the sync interval 3s and the node interval 4s", o.Environments)
	}
	if _, err := app.ParseOptions([]string{"-environments-sync-interval", "3s"}); err == nil {
		t.Error("-environments-sync-interval without -environments must be rejected")
	}
}

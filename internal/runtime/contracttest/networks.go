package contracttest

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

// NetworkEnvironment is one implementation of environment.NetworkRuntime and the access to what
// it holds.
type NetworkEnvironment struct {
	// Runtime is a synced runtime with no network.
	Runtime environment.NetworkRuntime
	// Unsynced is a runtime before its first synchronization.
	Unsynced environment.NetworkRuntime
	// Held describes what is held for the network of the name, "" when nothing is. Equal texts
	// mean equal settings.
	Held func(t *testing.T, name string) string
	// Writes counts the writes made so far for the network of the name.
	Writes func(t *testing.T, name string) int
	// Change changes the settings of the network of the request without the runtime.
	Change func(t *testing.T, r network.Request)
	// Settle waits until Runtime sees what is held for the network of the name.
	Settle func(t *testing.T, name string)
}

// Networks checks the contract of the networks. newEnvironment returns a new implementation.
func Networks(t *testing.T, newEnvironment func(t *testing.T) NetworkEnvironment) {
	t.Helper()
	t.Run("the same apply twice changes nothing", func(t *testing.T) {
		n := newEnvironment(t)
		r := networkRequest(network.AllowedProject)
		name := r.ID.String()
		n.apply(t, r)
		held, writes := n.Held(t, name), n.Writes(t, name)
		if held == "" {
			t.Fatal("nothing is held after an apply")
		}
		n.apply(t, r)
		if got := n.Held(t, name); got != held {
			t.Errorf("held after the second apply = %s, want %s", got, held)
		}
		if got := n.Writes(t, name); got != writes {
			t.Errorf("writes after the second apply = %d, want %d", got, writes)
		}
		n.observed(t, name, network.ObservedCreated)
	})
	t.Run("an apply follows a changed request", func(t *testing.T) {
		n := newEnvironment(t)
		r := networkRequest(network.AllowedIsolated)
		name := r.ID.String()
		n.apply(t, r)
		isolated := n.Held(t, name)
		r.AllowedScope = network.AllowedProject
		n.apply(t, r)
		if n.Held(t, name) == isolated {
			t.Fatal("the network holds the old scope")
		}
		r.AllowedScope = network.AllowedIsolated
		n.apply(t, r)
		if got := n.Held(t, name); got != isolated {
			t.Errorf("held = %s, want %s", got, isolated)
		}
	})
	t.Run("an apply restores a changed network", func(t *testing.T) {
		n := newEnvironment(t)
		r := networkRequest(network.AllowedIsolated)
		name := r.ID.String()
		n.apply(t, r)
		held := n.Held(t, name)
		n.Change(t, r)
		n.Settle(t, name)
		if n.Held(t, name) == held {
			t.Fatal("the change did not change what is held")
		}
		n.apply(t, r)
		if got := n.Held(t, name); got != held {
			t.Errorf("held = %s, want %s", got, held)
		}
	})
	t.Run("a delete removes the network and an absent one is success", func(t *testing.T) {
		n := newEnvironment(t)
		r := networkRequest(network.AllowedIsolated)
		name := r.ID.String()
		if err := n.Runtime.Delete(t.Context(), name); err != nil {
			t.Fatalf("Delete of an absent network = %v", err)
		}
		n.apply(t, r)
		for range 2 {
			if err := n.Runtime.Delete(t.Context(), name); err != nil {
				t.Fatalf("Delete = %v", err)
			}
		}
		n.Settle(t, name)
		if got := n.Held(t, name); got != "" {
			t.Errorf("held after the delete = %s", got)
		}
		n.observed(t, name, network.ObservedAbsent)
	})
	t.Run("an unknown network is absent", func(t *testing.T) {
		n := newEnvironment(t)
		n.observed(t, networkRequest(network.AllowedIsolated).ID.String(), network.ObservedAbsent)
	})
	t.Run("observe before the synchronization is an error", func(t *testing.T) {
		n := newEnvironment(t)
		reports, err := n.Unsynced.Observe(t.Context(), []string{networkRequest(network.AllowedIsolated).ID.String()})
		if err == nil {
			t.Errorf("Observe = %+v, want an error", reports)
		}
	})
}

func networkRequest(scope network.AllowedScope) network.Request {
	id := entity.NewID[entity.NetworkKind](uuid.Must(uuid.NewV7()))
	return network.Request{
		Name: id.String(), Driver: "overlay", ID: id,
		ProjectID: entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())), AllowedScope: scope,
	}
}

// apply applies the request and waits until the runtime sees it.
func (n NetworkEnvironment) apply(t *testing.T, r network.Request) {
	t.Helper()
	if reply, err := n.Runtime.Apply(t.Context(), r); err != nil || reply.Rejected {
		t.Fatalf("Apply = %+v, %v", reply, err)
	}
	n.Settle(t, r.ID.String())
}

func (n NetworkEnvironment) observed(t *testing.T, name string, want network.ObservedState) {
	t.Helper()
	got, err := n.Runtime.Observe(t.Context(), []string{name})
	if err != nil || len(got) != 1 || got[0].State != want {
		t.Errorf("Observe = %+v, %v, want %s", got, err, want)
	}
}

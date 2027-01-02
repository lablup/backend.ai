package environment_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/worker/environment"
)

func TestTheReplicaGroupRouterNeedsARegisteredAndSyncedEnvironment(t *testing.T) {
	f := fakeRegistry(t, 4)
	router := environment.NewReplicaGroupRouter(f.reg)
	group := entity.NewID[replicagroup.ReplicaGroupKind](uuid.Must(uuid.NewV7()))
	if err := router.Delete(t.Context(), newID(), group); err == nil {
		t.Error("a call to an environment that is not registered succeeded")
	}
	f.a.SetSynced(false)
	if err := router.Delete(t.Context(), f.aID, group); err == nil {
		t.Error("a call to an environment that is not synced succeeded")
	}
	f.a.SetSynced(true)
	if err := router.Delete(t.Context(), f.aID, group); err != nil {
		t.Error(err)
	}
}

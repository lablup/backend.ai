package kubernetes_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/deployment/replicagroup"
	"github.com/lablup/backend.ai/internal/runtime/kubernetes"
)

func TestAReplicaGroupApplyAndScaleAreRejectedAndMakeNoObject(t *testing.T) {
	e := newEnv(t, nil)
	groups := e.rt.ReplicaGroups()
	id := newID[deployment.ReplicaGroupKind]()
	spec := replicagroup.ReplicaGroupSpec{Group: id}
	applied, err := groups.Apply(t.Context(), spec)
	if err != nil || !applied.Rejected || applied.Code != "replica_group_unsupported" {
		t.Errorf("Apply = %+v, %v, want a rejection", applied, err)
	}
	scaled, err := groups.Scale(t.Context(), id, replicagroup.Scale{Fixed: &replicagroup.FixedScale{Replicas: 1}})
	if err != nil || !scaled.Rejected || scaled.Code != "replica_group_unsupported" {
		t.Errorf("Scale = %+v, %v, want a rejection", scaled, err)
	}
	if actions := e.client.Actions(); len(actions) != 0 {
		t.Errorf("actions = %v, want none", actions)
	}
}

func TestDeletingAnAbsentReplicaGroupSucceeds(t *testing.T) {
	e := newEnv(t, nil)
	if err := e.rt.ReplicaGroups().Delete(t.Context(), newID[deployment.ReplicaGroupKind]()); err != nil {
		t.Errorf("Delete = %v", err)
	}
}

func TestReplicaGroupsAreObservedAbsentOnceTheCacheIsSynchronized(t *testing.T) {
	e := newEnv(t, nil)
	ids := []deployment.ReplicaGroupID{newID[deployment.ReplicaGroupKind](), newID[deployment.ReplicaGroupKind]()}
	if _, err := e.rt.ReplicaGroups().Observe(t.Context(), ids); !errors.Is(err, kubernetes.ErrNotSynced) {
		t.Errorf("Observe before the sync = %v, want ErrNotSynced", err)
	}
	e.start(t)
	reports, err := e.rt.ReplicaGroups().Observe(t.Context(), ids)
	if err != nil || len(reports) != len(ids) {
		t.Fatalf("Observe = %+v, %v, want one report for each group", reports, err)
	}
	for i, r := range reports {
		if r.Group != ids[i] || !r.Absent {
			t.Errorf("report %d = %+v, want absent %s", i, r, ids[i])
		}
	}
}

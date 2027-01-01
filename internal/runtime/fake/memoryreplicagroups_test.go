package fake_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/executionenvironment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/runtime/contracttest"
	"github.com/lablup/backend.ai/internal/runtime/fake"
)

func TestMemoryReplicaGroupsFollowTheContract(t *testing.T) {
	cases := map[string]executionenvironment.Capabilities{
		"the environment chooses the nodes": {PlacesReplicas: true, MultiContainerReplicas: true, AutoScale: true},
		"the worker chooses the nodes":      {},
	}
	for name, capabilities := range cases {
		t.Run(name, func(t *testing.T) {
			contracttest.ReplicaGroups(t, func(*testing.T) contracttest.ReplicaGroupEnvironment {
				groups := fake.NewMemoryReplicaGroups(capabilities)
				groups.SetSynced(false)
				return contracttest.ReplicaGroupEnvironment{
					Runtime: groups, Capabilities: capabilities,
					Sync:   func() { groups.SetSynced(true) },
					Settle: groups.Settle,
					HoldAutoScaling: func(id replicagroup.ReplicaGroupID) func() {
						groups.HoldAutoScaling(id)
						return func() { groups.ReleaseAutoScaling(id) }
					},
					ResourceGroup: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())),
					Agent:         entity.NewID[entity.AgentKind](uuid.Must(uuid.NewV7())),
				}
			})
		})
	}
}

func TestMemoryReplicaGroupsRejectWhatTheyCannotPlace(t *testing.T) {
	groups := fake.NewMemoryReplicaGroups(executionenvironment.Capabilities{AutoScale: true})
	group := entity.NewID[replicagroup.ReplicaGroupKind](uuid.Must(uuid.NewV7()))
	revision := entity.NewFieldID[deploymententity.RevisionKind](uuid.Must(uuid.NewV7()))
	applied, err := groups.Apply(t.Context(), replicagroup.ReplicaGroupSpec{
		Group: group, Target: revision, Revisions: []replicagroup.RevisionSpec{{Revision: revision}},
	})
	if err != nil || applied.Rejected {
		t.Fatalf("Apply = %+v, %v, want success", applied, err)
	}
	slot := replicagroup.ReplicaSlot{ID: "slot", Revision: revision}
	cases := map[string]replicagroup.Scale{
		"auto scaling without placement": {Auto: &replicagroup.AutoScale{Min: 1, Max: 2}},
		"two slots of one id": {Fixed: &replicagroup.FixedScale{
			Replicas: 2, Slots: []replicagroup.ReplicaSlot{slot, slot},
		}},
	}
	for name, scale := range cases {
		reply, err := groups.Scale(t.Context(), group, scale)
		if err != nil || !reply.Rejected || reply.Code == "" {
			t.Errorf("%s: Scale = %+v, %v, want a rejection", name, reply, err)
		}
	}
}

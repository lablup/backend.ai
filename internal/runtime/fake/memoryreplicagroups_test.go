package fake_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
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

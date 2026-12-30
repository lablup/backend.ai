package deploymentstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
)

func TestChildOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	t.Run("revisions", func(t *testing.T) {
		spec, orders := deploymentstore.RevisionSpecOf(e.store)
		searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	})
	t.Run("groups", func(t *testing.T) {
		spec, orders := deploymentstore.GroupSpecOf(e.store)
		searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	})
	t.Run("replicas", func(t *testing.T) {
		spec, orders := deploymentstore.ReplicaSpecOf(e.store)
		searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	})
	t.Run("agents", func(t *testing.T) {
		spec, orders := deploymentstore.AgentSpecOf(e.store)
		searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	})
	t.Run("rules", func(t *testing.T) {
		spec, orders := deploymentstore.RuleSpecOf(e.store)
		searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	})
}

func TestUpdateGroupWeightOfANonTargetGroupIsAConflict(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	group := e.replicaGroup(t, id, e.revision(t, id, 1))
	_, err := e.store.UpdateGroupWeight(e.admin, entity.NewID[deployment.ReplicaGroupKind](group), 50)
	wantKind(t, err, errcode.Conflict)
	if e.wake.n.Load() != 0 {
		t.Fatal("a refused change does not wake the worker")
	}
}

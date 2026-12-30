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
	t.Run("tokens", func(t *testing.T) {
		spec, orders := deploymentstore.TokenSpecOf(e.store)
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

// The read of the old tokens of a deployment answers the rows of the table, which no API
// writes.
func TestDeploymentTokensAreSearched(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	token := e.scan(t, `INSERT INTO deployment_access_tokens (deployment_id, token_hash) VALUES ($1, sha256('old')) RETURNING id`, id.UUID())
	res, err := e.store.SearchTokens(e.admin, id, deployment.Search[deployment.AccessTokenFilter, deployment.AccessTokenOrder]{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID.UUID() != token || res.Items[0].ExpiresAt != nil {
		t.Fatalf("tokens = %+v, %v", res, err)
	}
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

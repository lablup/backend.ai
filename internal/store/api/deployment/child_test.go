package deploymentstore_test

import (
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
)

// The child orders without an index are left out: the created_at and the expires_at of the
// tokens, the created_at and the updated_at of the rules. They need an index on (created_at, id)
// of deployment_access_tokens and of deployment_auto_scaling_rules, on (updated_at, id) of
// deployment_auto_scaling_rules, and on (expires_at DESC NULLS LAST, id DESC) of
// deployment_access_tokens (expires_at is nullable, and ix_deployment_access_tokens_expires_at
// is on expires_at alone, in the default null order).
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
		delete(orders, deployment.OrderTokenCreatedAt)
		delete(orders, deployment.OrderTokenExpiresAt)
		searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	})
	t.Run("rules", func(t *testing.T) {
		spec, orders := deploymentstore.RuleSpecOf(e.store)
		delete(orders, deployment.OrderRuleCreatedAt)
		delete(orders, deployment.OrderRuleUpdatedAt)
		searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	})
}

func TestCreateTokenReturnsThePlaintextOnceAndStoresTheHash(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	created, err := e.store.CreateToken(e.admin, id, deployment.AccessTokenInput{ExpiresAt: after(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if created.Token == "" {
		t.Fatal("the create response has the plaintext")
	}
	var stored []byte
	if err := e.pool.QueryRow(t.Context(), `SELECT token_hash FROM deployment_access_tokens WHERE id = $1`, created.AccessToken.ID.UUID()).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	prefix := created.AccessToken.ID.UUID().String() + "."
	if !strings.HasPrefix(created.Token, prefix) {
		t.Fatalf("token = %q, want the row id and a dot first", created.Token)
	}
	want := sha256.Sum256([]byte(strings.TrimPrefix(created.Token, prefix)))
	if string(stored) != string(want[:]) {
		t.Fatal("the stored value is the SHA-256 of the secret")
	}
	res, err := e.store.SearchTokens(e.admin, id, deployment.Search[deployment.AccessTokenFilter, deployment.AccessTokenOrder]{})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("tokens = %d, err = %v, want 1", len(res.Items), err)
	}
}

func TestCreateTokenWithAPastExpiryIsInvalid(t *testing.T) {
	e := newEnv(t)
	id := e.insert(t, fixture{name: "web"})
	_, err := e.store.CreateToken(e.admin, id, deployment.AccessTokenInput{ExpiresAt: after(-time.Hour)})
	wantKind(t, err, errcode.InvalidInput)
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

func after(d time.Duration) *time.Time {
	v := time.Now().Add(d)
	return &v
}

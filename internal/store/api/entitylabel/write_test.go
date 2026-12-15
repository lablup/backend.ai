package entitylabelstore_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// node makes the graph node of an owner, which a label needs.
func (e *env) node(t *testing.T, id uuid.UUID) entity.RuntimeID {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2)`, string(typeDomain), id); err != nil {
		t.Fatal(err)
	}
	return entity.RuntimeID{Type: typeDomain, UUID: id}
}

func TestSetAddsAndUpdates(t *testing.T) {
	e := newEnv(t)
	target := e.node(t, newOwner())
	first, err := e.store.Set(e.admin, entitylabel.SetInput{Target: target, Key: "env", Value: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	same, err := e.store.Set(e.admin, entitylabel.SetInput{Target: target, Key: "env", Value: "dev"})
	if err != nil || same.ID != first.ID || !same.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("the same value = %+v, %v; want the row and updated_at unchanged", same, err)
	}
	changed, err := e.store.Set(e.admin, entitylabel.SetInput{Target: target, Key: "env", Value: "prod"})
	if err != nil || changed.ID != first.ID || changed.Value != "prod" || !changed.UpdatedAt.After(first.UpdatedAt) {
		t.Fatalf("a new value = %+v, %v", changed, err)
	}
}

func TestSetNeedsUpdateOnTheTarget(t *testing.T) {
	e := newEnv(t)
	target := e.node(t, newOwner())
	in := entitylabel.SetInput{Target: target, Key: "k", Value: "v"}
	if _, err := e.store.Set(e.user, in); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("set without UPDATE = %v, want Forbidden", err)
	}
	e.grant[target] = rbac.PermissionUpdate
	if _, err := e.store.Set(e.user, in); err != nil {
		t.Fatalf("set with UPDATE = %v", err)
	}
}

func TestSetOnAMissingTargetIsNotFound(t *testing.T) {
	e := newEnv(t)
	missing := entity.RuntimeID{Type: typeDomain, UUID: newOwner()}
	if _, err := e.store.Set(e.admin, entitylabel.SetInput{Target: missing, Key: "k", Value: "v"}); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("set on a missing target = %v, want NotFound", err)
	}
}

func TestPartialBulkSetKeepsTargetsApart(t *testing.T) {
	e := newEnv(t)
	allowed, denied := e.node(t, newOwner()), e.node(t, newOwner())
	e.grant[allowed] = rbac.PermissionUpdate
	res, err := e.store.PartialBulkSet(e.user, []entitylabel.SetInput{
		{Target: allowed, Key: "a", Value: "1"}, {Target: allowed, Key: "b", Value: "2"}, {Target: denied, Key: "a", Value: "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Labels) != 2 || len(res.Failed) != 1 || res.Failed[0].Target != denied || !errors.Is(res.Failed[0].Err, errcode.Forbidden) {
		t.Fatalf("bulk set = %+v", res)
	}
}

func TestSetOnAnUnregisteredTypeIsInvalid(t *testing.T) {
	e := newEnv(t)
	bad := entity.RuntimeID{Type: "Not A Type", UUID: newOwner()}
	if _, err := e.store.Set(e.admin, entitylabel.SetInput{Target: bad, Key: "k", Value: "v"}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("set on a bad type = %v, want InvalidInput", err)
	}
}

// A purge of the target node that is not committed yet holds the write back, and the write
// then finds no node.
func TestSetWaitsForAPurgeOfTheTarget(t *testing.T) {
	e := newEnv(t)
	target := e.node(t, newOwner())
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `DELETE FROM virtual_entities WHERE entity_type = $1 AND entity_id = $2`, string(target.Type), target.UUID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.store.Set(e.admin, entitylabel.SetInput{Target: target, Key: "k", Value: "v"})
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("the write did not wait for the purge: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, errcode.NotFound) {
		t.Fatalf("set after the purge = %v, want NotFound", err)
	}
}

func TestBulkGetOfOnlyMissingIdsFailsEachWithForbidden(t *testing.T) {
	e := newEnv(t)
	ids := []entity.EntityLabelID{entity.NewFieldID[entity.EntityLabelKind](newOwner()), entity.NewFieldID[entity.EntityLabelKind](newOwner())}
	res, err := e.store.BulkGet(e.admin, ids)
	if err != nil || len(res.Successes) != 0 || len(res.Failed) != 2 {
		t.Fatalf("BulkGet of missing ids = %+v, %v", res, err)
	}
	for _, f := range res.Failed {
		if !errors.Is(f.Err, errcode.Forbidden) {
			t.Fatalf("failure = %v, want Forbidden", f.Err)
		}
	}
}

func TestGetAndPurgeFollowTheOwner(t *testing.T) {
	e := newEnv(t)
	target := e.node(t, newOwner())
	l, err := e.store.Set(e.admin, entitylabel.SetInput{Target: target, Key: "k", Value: "v"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.user, l.ID); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("get without READ = %v, want Forbidden", err)
	}
	e.grant[target] = rbac.PermissionRead
	if got, err := e.store.Get(e.user, l.ID); err != nil || got.ID != l.ID {
		t.Fatalf("get with READ = %+v, %v", got, err)
	}
	if _, err := e.store.Purge(e.user, l.ID); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("purge with READ only = %v, want Forbidden", err)
	}
	e.grant[target] = rbac.PermissionUpdate
	if _, err := e.store.Purge(e.user, l.ID); err != nil {
		t.Fatalf("purge with UPDATE = %v", err)
	}
	if _, err := e.store.Get(e.admin, l.ID); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("get after the purge = %v, want Forbidden", err)
	}
}

func TestScopedSearchRefusesAllWhenOneTargetIsRefused(t *testing.T) {
	e := newEnv(t)
	a, b := e.node(t, newOwner()), e.node(t, newOwner())
	for _, tgt := range []entity.RuntimeID{a, b} {
		if _, err := e.store.Set(e.admin, entitylabel.SetInput{Target: tgt, Key: "k", Value: "v"}); err != nil {
			t.Fatal(err)
		}
	}
	e.grant[a] = rbac.PermissionRead
	in := entitylabel.ScopedSearchInput{Targets: []entity.RuntimeID{a, b}}
	if _, err := e.store.ScopedSearch(e.user, in); err == nil {
		t.Fatal("a refused target must refuse the search")
	}
	e.grant[b] = rbac.PermissionRead
	res, err := e.store.ScopedSearch(e.user, in)
	if err != nil || res.Total != 2 {
		t.Fatalf("scoped search = %+v, %v", res, err)
	}
}

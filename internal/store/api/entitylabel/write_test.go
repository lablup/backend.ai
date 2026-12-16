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

func missingLabel() entity.EntityLabelID {
	return entity.NewFieldID[entity.EntityLabelKind](newOwner())
}

func TestBulkGetOfOnlyMissingIdsFailsEachWithNotFoundForSuperadmin(t *testing.T) {
	e := newEnv(t)
	ids := []entity.EntityLabelID{missingLabel(), missingLabel()}
	res, err := e.store.BulkGet(e.admin, ids)
	if err != nil || len(res.Successes) != 0 || len(res.Failed) != 2 {
		t.Fatalf("BulkGet of missing ids = %+v, %v", res, err)
	}
	for _, f := range res.Failed {
		if !errors.Is(f.Err, errcode.NotFound) {
			t.Fatalf("failure = %v, want NotFound", f.Err)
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
	if _, err := e.store.Get(e.user, l.ID); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("get without READ = %v, want InvalidInput", err)
	}
	e.grant[target] = rbac.PermissionRead
	if got, err := e.store.Get(e.user, l.ID); err != nil || got.ID != l.ID {
		t.Fatalf("get with READ = %+v, %v", got, err)
	}
	if _, err := e.store.Purge(e.user, l.ID); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("purge with READ only = %v, want InvalidInput", err)
	}
	e.grant[target] = rbac.PermissionUpdate
	if _, err := e.store.Purge(e.user, l.ID); err != nil {
		t.Fatalf("purge with UPDATE = %v", err)
	}
	if _, err := e.store.Get(e.admin, l.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("get after the purge = %v, want NotFound", err)
	}
}

func TestAMissingLabelAnswersAsALabelOfAnotherOwner(t *testing.T) {
	e := newEnv(t)
	target := e.node(t, newOwner())
	l, err := e.store.Set(e.admin, entitylabel.SetInput{Target: target, Key: "k", Value: "v"})
	if err != nil {
		t.Fatal(err)
	}
	missing := missingLabel()
	t.Run("get", func(t *testing.T) {
		_, refused := e.store.Get(e.user, l.ID)
		_, absent := e.store.Get(e.user, missing)
		if refused == nil || absent == nil || refused.Error() != absent.Error() {
			t.Fatalf("refused = %v, absent = %v", refused, absent)
		}
		if _, err := e.store.Get(e.admin, missing); !errors.Is(err, errcode.NotFound) {
			t.Fatalf("superadmin get of a missing label = %v, want NotFound", err)
		}
	})
	t.Run("purge", func(t *testing.T) {
		_, refused := e.store.Purge(e.user, l.ID)
		_, absent := e.store.Purge(e.user, missing)
		if refused == nil || absent == nil || refused.Error() != absent.Error() {
			t.Fatalf("refused = %v, absent = %v", refused, absent)
		}
		if _, err := e.store.Purge(e.admin, missing); !errors.Is(err, errcode.NotFound) {
			t.Fatalf("superadmin purge of a missing label = %v, want NotFound", err)
		}
	})
	t.Run("bulk get", func(t *testing.T) {
		res, err := e.store.BulkGet(e.user, []entity.EntityLabelID{l.ID, missing})
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 2 {
			t.Fatalf("BulkGet = %+v, %v", res, err)
		}
		if res.Failed[0].Err.Error() != res.Failed[1].Err.Error() {
			t.Fatalf("the answers differ: %v and %v", res.Failed[0].Err, res.Failed[1].Err)
		}
	})
	t.Run("bulk purge", func(t *testing.T) {
		res, err := e.store.PartialBulkPurge(e.user, []entity.EntityLabelID{l.ID, missing})
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 2 {
			t.Fatalf("PartialBulkPurge = %+v, %v", res, err)
		}
		if res.Failed[0].Err.Error() != res.Failed[1].Err.Error() {
			t.Fatalf("the answers differ: %v and %v", res.Failed[0].Err, res.Failed[1].Err)
		}
	})
}

func TestBulkGetAndPurgeOfOwnLabelsSucceed(t *testing.T) {
	e := newEnv(t)
	target := e.node(t, newOwner())
	var ids []entity.EntityLabelID
	for _, k := range []string{"a", "b"} {
		l, err := e.store.Set(e.admin, entitylabel.SetInput{Target: target, Key: k, Value: "v"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, l.ID)
	}
	e.grant[target] = rbac.PermissionRead | rbac.PermissionUpdate
	got, err := e.store.BulkGet(e.user, ids)
	if err != nil || len(got.Successes) != 2 || len(got.Failed) != 0 {
		t.Fatalf("BulkGet = %+v, %v", got, err)
	}
	purged, err := e.store.PartialBulkPurge(e.user, ids)
	if err != nil || len(purged.Successes) != 2 || len(purged.Failed) != 0 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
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

// A target whose state is purging takes no label write, a ready one does.
func TestSetOnAPurgingTargetIsAConflict(t *testing.T) {
	e := newEnv(t)
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ('label-purging', 'ready') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	target := e.node(t, id)
	in := entitylabel.SetInput{Target: target, Key: "k", Value: "v"}
	if _, err := e.store.Set(e.admin, in); err != nil {
		t.Fatalf("set on a ready target = %v", err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE domains SET state = 'purging', desired_state = 'purged', deleted_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Set(e.admin, in); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("set on a purging target = %v, want Conflict", err)
	}
}

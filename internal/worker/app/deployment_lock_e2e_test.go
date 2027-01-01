package app_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// A scale of two groups of different owners takes the locks of the session creations of all of
// them at once, in order, as the session create of the API server does. While another
// transaction holds the first lock of that order, the scale holds none of the others, so the
// other transaction can take them without waiting for the scale: no cycle, no deadlock.
func TestAScaleTakesTheCreationLocksOfAllItsGroupsInOneOrder(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	// The rows of group B are made before the rows of group A, so every id of B sorts below
	// every id of A, and group A has the lower group id, so the scale handles it first. The
	// first lock of the order is then one only group B needs: a scale that took the locks one
	// group at a time would hold the locks of A while it waits for B.
	type rows struct{ domain, owner, project uuid.UUID }
	makeRows := func() rows {
		domain := h.scan(`INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+tail())
		h.domain = domain
		h.owner, h.proj = h.user(), h.project()
		return rows{domain, h.owner, h.proj}
	}
	use := func(r rows) { h.domain, h.owner, h.proj = r.domain, r.owner, r.project }
	b, a := makeRows(), makeRows()
	use(a)
	first := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	use(b)
	second := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	if first.group.String() >= second.group.String() {
		t.Fatal("the groups are not in the order of the test")
	}
	for _, d := range []deployed{first, second} {
		h.exec(`UPDATE replica_groups SET target_revision_id = $2, desired_target_replica_count = 1 WHERE id = $1`, d.group, d.current)
	}

	ids := []string{a.domain.String(), a.owner.String(), a.project.String(), b.domain.String(), b.owner.String(), b.project.String()}
	slices.Sort(ids)
	if ids[0] != b.domain.String() {
		t.Fatalf("the first lock of the order is %s, want the domain of group B", ids[0])
	}

	api, err := h.pool.Begin(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = api.Rollback(h.ctx) }()
	if _, err := api.Exec(h.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('session_create:' || $1::text, 0))`, ids[0]); err != nil {
		t.Fatal(err)
	}

	groups := []deployment.ReplicaGroupID{entity.NewID[deployment.ReplicaGroupKind](first.group), entity.NewID[deployment.ReplicaGroupKind](second.group)}
	done := make(chan error, 1)
	go func() {
		out, err := h.store.ScaleGroups(h.ctx, deployment.GroupReady, groups)
		if err == nil && len(out.Changed) != len(groups) {
			err = errScaled(out.Changed)
		}
		done <- err
	}()

	waiting := false
	for range 500 {
		if err := h.pool.QueryRow(h.ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !waiting {
		select {
		case err := <-done:
			t.Fatalf("the scale ended without waiting: %v", err)
		default:
		}
		t.Fatal("the scale did not wait for the first lock")
	}
	for _, id := range ids[1:] {
		var got bool
		if err := api.QueryRow(h.ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('session_create:' || $1::text, 0))`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if !got {
			t.Fatalf("the scale holds the lock of %s while it waits for the first one: the locks are not taken in one order", id)
		}
	}
	if err := api.Commit(h.ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the scale did not finish after the lock was released")
	}
	for _, g := range []uuid.UUID{first.group, second.group} {
		if n := h.count(`SELECT count(*) FROM replicas WHERE replica_group_id = $1`, g); n == 0 {
			t.Errorf("group %s made no replica", g)
		}
	}
}

type errScaled []deployment.ReplicaGroupID

func (e errScaled) Error() string { return "the scale changed fewer groups than it was given" }

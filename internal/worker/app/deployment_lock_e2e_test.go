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
	h := newHarness(t)
	first := h.newDeployed(deployment.StrategyRolling, `{}`, 0)
	owner1, proj1 := h.owner, h.proj
	h.owner, h.proj = h.user(), h.project()
	second := h.newDeployed(deployment.StrategyRolling, `{}`, 0)

	for _, d := range []deployed{first, second} {
		h.exec(`UPDATE replica_groups SET target_revision_id = $2, desired_target_replica_count = 1 WHERE id = $1`, d.group, d.current)
	}

	ids := []string{owner1.String(), proj1.String(), h.owner.String(), h.proj.String(), h.domain.String()}
	slices.Sort(ids)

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
		if err := h.pool.QueryRow(h.ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted)`).Scan(&waiting); err != nil {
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

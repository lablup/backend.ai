package ingressuse_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

const (
	unsetDefault = `UPDATE ingress_gateway_groups SET is_default = false WHERE is_default AND purpose = 'authenticated'`
	addDefault   = `WITH g AS (INSERT INTO ingress_gateway_groups (name, purpose, network, is_default) VALUES ('next', 'authenticated', 'external', true) RETURNING id)
		INSERT INTO virtual_entities (entity_type, entity_id) SELECT 'ingress_gateway_group', id FROM g`
)

// link writes the default relation of holder, as a create does, and reports whether there was
// a default group.
func link(ctx context.Context, pool *pgxpool.Pool, holder entity.RuntimeID) (bool, error) {
	var found bool
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		relation, ok, err := ingressuse.New().DefaultFor(ctx, tx, holder)
		if err != nil || !ok {
			return err
		}
		found = true
		_, err = row.LinkCreated(ctx, graph.New(), tx, relation)
		return err
	})
	return found, err
}

func linked(t *testing.T, pool *pgxpool.Pool, holder entity.RuntimeID) string {
	t.Helper()
	var out string
	err := pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(g.name, ',' ORDER BY g.name), '')
		FROM entity_ingress_gateway_group_relations r JOIN ingress_gateway_groups g ON g.id = r.ingress_gateway_group_id
		WHERE r.entity_id = $1`, holder.UUID).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestNoRelationWithoutADefaultAuthenticatedGroup(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{}).Runtime()
	if _, err := pool.Exec(t.Context(), unsetDefault); err != nil {
		t.Fatal(err)
	}
	found, err := link(t.Context(), pool, domain)
	if err != nil || found {
		t.Fatalf("link = %v, %v, want no default", found, err)
	}
	if got := linked(t, pool, domain); got != "" {
		t.Errorf("groups = %q, want none", got)
	}
}

// A create that runs while the default moves waits for the move and gets the new default, so
// a purge of the previous default cannot leave it with no relation.
func TestACreateDuringAMoveOfTheDefaultGetsTheNewOne(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	domain := seed.NewDomain(t, pool, seed.Domain{}).Runtime()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	move, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = move.Rollback(context.Background()) }()
	if err := ingressuse.New().LockDefault(ctx, move, "authenticated"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{unsetDefault, addDefault} {
		if _, err := move.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	done := make(chan error, 1)
	go func() {
		_, err := link(ctx, pool, domain)
		done <- err
	}()
	waitForLock(ctx, t, pool)
	if err := move.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := linked(t, pool, domain); got != "next" {
		t.Errorf("groups = %q, want next", got)
	}
}

// A create does not wait for another create that has not committed. One that does ends in the
// deadline of ctx.
func TestCreatesDoNotWaitForEachOther(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	first := seed.NewDomain(t, pool, seed.Domain{}).Runtime()
	second := seed.NewDomain(t, pool, seed.Domain{}).Runtime()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	open, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = open.Rollback(context.Background()) }()
	relation, found, err := ingressuse.New().DefaultFor(ctx, open, first)
	if err != nil || !found {
		t.Fatalf("DefaultFor = %v, %v, want the default", found, err)
	}
	if _, err := row.LinkCreated(ctx, graph.New(), open, relation); err != nil {
		t.Fatal(err)
	}

	if found, err := link(ctx, pool, second); err != nil || !found {
		t.Fatalf("link = %v, %v, want it to end while the first create is open", found, err)
	}
}

// waitForLock returns once a session of the database waits for an advisory lock. A create that
// does not wait ends in the deadline of ctx.
func waitForLock(ctx context.Context, t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	for waiting := false; !waiting; {
		err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks
			WHERE locktype = 'advisory' AND NOT granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&waiting)
		if err != nil {
			t.Fatalf("the create did not wait for the move: %v", err)
		}
	}
}

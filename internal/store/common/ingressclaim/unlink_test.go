package ingressclaim_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// app is the input of a frontend of an app of a new session.
func (e *env) app(group entity.RuntimeID, appName string) ingressclaim.Input {
	return ingressclaim.Input{Target: e.target(entity.SessionKind{}.Type()), AppName: &appName, Group: group, Protocol: ingressclaim.ProtocolHTTP}
}

// waitForRowLock returns once a session of the database waits for a lock of a row. A statement
// that does not wait ends in the deadline of ctx.
func (e *env) waitForRowLock(ctx context.Context) {
	e.t.Helper()
	for waiting := false; !waiting; {
		err := e.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		if err != nil {
			e.t.Fatal(err)
		}
	}
}

// A create that comes while an unlink is open waits for it and is refused.
func TestACreateWaitsForAnUnlink(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	in := e.app(group, "jupyter")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	unlink, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unlink.Rollback(context.Background()) }()
	uses := ingressuse.New()
	if _, err := uses.LockGroup(ctx, unlink, group.UUID); err != nil {
		t.Fatal(err)
	}
	if _, err := row.PurgeRelation(ctx, graph.New(), unlink, uses.Relation(group.UUID, e.project.Runtime())); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
			_, err := e.writer.Create(ctx, tx, in)
			return err
		})
	}()
	e.waitForRowLock(ctx)
	if err := unlink.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("create: err = %v, want InvalidInput", err)
	}
}

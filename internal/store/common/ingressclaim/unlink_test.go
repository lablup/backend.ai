package ingressclaim_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/ingressclaim"
	"github.com/lablup/backend.ai/internal/store/common/ingressuse"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// app is the input of a frontend of an app of a new session.
func (e *env) app(group entity.RuntimeID, appName string) ingressclaim.Input {
	return ingressclaim.Input{Target: e.target(entity.SessionKind{}.Type()), AppName: &appName, Group: group, Protocol: ingressclaim.ProtocolHTTP}
}

func (e *env) unlinkProject(ctx context.Context, group entity.RuntimeID) error {
	_, err := e.groups.UnlinkProject(ctx, ingressgroup.ProjectRelation{HolderID: e.project, IngressGroupID: entity.NewID[ingressgroupid.Kind](group.UUID)})
	return err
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

func TestAnUnlinkKeepsFrontendsAndRefusesNewOnes(t *testing.T) {
	t.Parallel()
	for _, holder := range []string{"domain", "project"} {
		t.Run(holder, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			group, other := e.group("web"), e.group("other")
			kept := e.app(group, "jupyter")
			if _, err := e.create(kept); err != nil {
				t.Fatal(err)
			}
			const tokens = `SELECT count(*) FROM ingress_access_tokens t JOIN ingress_frontends f ON f.id = t.ingress_frontend_id WHERE f.ingress_group_id = $1`
			e.exec(`INSERT INTO ingress_access_tokens (ingress_frontend_id, token_hash, expires_at)
				SELECT id, decode(repeat('00', 32), 'hex'), now() + interval '1 day' FROM ingress_frontends WHERE ingress_group_id = $1`, group.UUID)
			movedIn := e.app(other, "lab")
			moved, err := e.create(movedIn)
			if err != nil {
				t.Fatal(err)
			}

			id := ingressgroupid.IngressGroupID(entity.NewID[ingressgroupid.Kind](group.UUID))
			if holder == "domain" {
				_, err = e.groups.UnlinkDomain(e.admin, ingressgroup.DomainRelation{HolderID: e.domain, IngressGroupID: id})
			} else {
				_, err = e.groups.UnlinkProject(e.admin, ingressgroup.ProjectRelation{HolderID: e.project, IngressGroupID: id})
			}
			if err != nil {
				t.Fatal(err)
			}
			if n, k := e.count(`SELECT count(*) FROM ingress_frontends WHERE ingress_group_id = $1`, group.UUID), e.count(tokens, group.UUID); n != 1 || k != 1 {
				t.Errorf("frontends = %d, tokens = %d, want both kept", n, k)
			}
			if _, err := e.create(e.app(group, "vscode")); !errors.Is(err, errcode.InvalidInput) {
				t.Errorf("create: err = %v, want InvalidInput", err)
			}
			err = pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
				return e.writer.Regroup(t.Context(), tx, ingressclaim.Regroup{Target: movedIn.Target, Frontend: moved, Group: group, Protocol: movedIn.Protocol})
			})
			if !errors.Is(err, errcode.InvalidInput) {
				t.Errorf("move: err = %v, want InvalidInput", err)
			}
		})
	}
}

// A create that holds the group commits, and the unlink waits for it.
func TestAnUnlinkWaitsForACreate(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	group := e.group("web")
	in := e.app(group, "jupyter")
	ctx, cancel := context.WithTimeout(e.admin, time.Minute)
	defer cancel()
	create, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = create.Rollback(context.Background()) }()
	if _, err := e.writer.Create(ctx, create, in); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- e.unlinkProject(ctx, group) }()
	e.waitForRowLock(ctx)
	if err := create.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM ingress_frontends WHERE ingress_group_id = $1`, group.UUID); n != 1 {
		t.Errorf("frontends = %d, want 1", n)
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

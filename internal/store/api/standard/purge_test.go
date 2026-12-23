package standard_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// nameRows reads a widget as its name and ignores its state.
type nameRows struct{}

func (nameRows) Type() entity.Type { return widgetType }

func (nameRows) Ops() standard.Ops {
	return standard.Ops{
		Purge:            rbac.SingleOp{Operation: widgetOp(rbac.PermissionHardDelete, errcode.Purge, "purge_widget")},
		PartialBulkPurge: rbac.BulkOp{Operation: widgetOp(rbac.PermissionHardDelete, errcode.Purge, "partial_bulk_purge_widgets")},
	}
}

func (nameRows) ValidateIDs(errcode.Operation, []widgetID) error { return nil }

func (nameRows) Read(ctx context.Context, tx pgx.Tx, id widgetID, op errcode.Operation) (string, error) {
	return nameResult(nameRow(ctx, tx, `SELECT name FROM widgets WHERE id = $1`, id), op)
}

func (nameRows) Lock(ctx context.Context, tx pgx.Tx, id widgetID, op errcode.Operation) (string, error) {
	return nameResult(nameRow(ctx, tx, `SELECT name FROM widgets WHERE id = $1 FOR UPDATE`, id), op)
}

type nameFound struct {
	name string
	err  error
}

func nameRow(ctx context.Context, tx pgx.Tx, sql string, id widgetID) nameFound {
	var f nameFound
	f.err = tx.QueryRow(ctx, sql, id.UUID()).Scan(&f.name)
	return f
}

func nameResult(f nameFound, op errcode.Operation) (string, error) {
	if errors.Is(f.err, pgx.ErrNoRows) {
		return "", errcode.NewEntity(widgetType, op, errcode.NotFound)
	}
	return f.name, f.err
}

func (r nameRows) PurgeRow(id widgetID) row.Purger {
	return widgetPurge{id: id}
}

type widgetPurge struct {
	id widgetID
}

func (p widgetPurge) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM widgets WHERE id = $1`, p.id.UUID())
	if err != nil {
		return false, db.TranslateError(err, widgetType, errcode.Purge)
	}
	return tag.RowsAffected() > 0, nil
}

func (p widgetPurge) Target() entity.RuntimeID { return p.id.Runtime() }

func (widgetPurge) Guards() []row.Guard { return nil }

func (widgetPurge) Conflicts() []row.Conflict { return nil }

type discard struct{}

func (discard) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type env struct {
	pool *pgxpool.Pool
	std  standard.Env
	rows nameRows
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	createWidgets(t, pool)
	if _, err := pool.Exec(t.Context(), `CREATE TABLE widget_children (id uuid PRIMARY KEY, widget_id uuid NOT NULL REFERENCES widgets (id))`); err != nil {
		t.Fatal(err)
	}
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	return &env{
		pool: pool,
		rows: nameRows{},
		std: standard.Env{
			Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: discard{}, Positions: writepos.New()},
			Graph:    graph.New(),
		},
	}
}

func actor(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// add inserts a widget and its graph node.
func (e *env) add(t *testing.T, name string) widgetID {
	t.Helper()
	id := newWidgetID()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO widgets (id, name, state) VALUES ($1, $2, 'ready')`, id.UUID(), name); err != nil {
		t.Fatal(err)
	}
	err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error { return e.std.Graph.ProvisionGlobal(t.Context(), tx, id.Runtime()) })
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// busy makes a row of widget_children name the widget: the foreign key refuses its delete.
func (e *env) busy(t *testing.T, id widgetID) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO widget_children (id, widget_id) VALUES ($1, $2)`, uuid.Must(uuid.NewV7()), id.UUID()); err != nil {
		t.Fatal(err)
	}
}

// present reports the row of the widgets table and the graph node of id.
func (e *env) present(t *testing.T, id widgetID) (rowFound, nodeFound bool) {
	t.Helper()
	err := e.pool.QueryRow(t.Context(), `SELECT
		EXISTS (SELECT 1 FROM widgets WHERE id = $1),
		EXISTS (SELECT 1 FROM virtual_entities WHERE entity_type = 'widget' AND entity_id = $1)`, id.UUID()).Scan(&rowFound, &nodeFound)
	if err != nil {
		t.Fatal(err)
	}
	return rowFound, nodeFound
}

func TestPurgeNowDeletesTheRowAndTheNodeAndReturnsTheRow(t *testing.T) {
	e := newEnv(t)
	id := e.add(t, "gone")

	got, err := standard.PurgeNow(actor(rbac.Superadmin), e.std, e.rows, id)
	if err != nil {
		t.Fatal(err)
	}
	if got != "gone" {
		t.Errorf("returned = %q, want the row as it was", got)
	}
	if r, n := e.present(t, id); r || n {
		t.Errorf("after the purge: row=%v node=%v, want both gone", r, n)
	}
}

func TestPurgeNowOfAMissingRowIsNotFound(t *testing.T) {
	e := newEnv(t)
	missing := newWidgetID()

	_, err := standard.PurgeNow(actor(rbac.Superadmin), e.std, e.rows, missing)
	if !errors.Is(err, errcode.NotFound) {
		t.Errorf("err = %v, want NotFound", err)
	}
}

func TestPurgeNowWithoutPermissionOfAMissingRowIsForbidden(t *testing.T) {
	e := newEnv(t)
	missing := newWidgetID()

	_, err := standard.PurgeNow(actor(rbac.User), e.std, e.rows, missing)
	if !errors.Is(err, errcode.Forbidden) {
		t.Errorf("err = %v, want Forbidden: the gate decides before the row is read", err)
	}
}

func TestPurgeNowWithoutGraphIsAnInternalError(t *testing.T) {
	e := newEnv(t)
	id := e.add(t, "kept")
	e.std.Graph = nil

	if _, err := standard.PurgeNow(actor(rbac.Superadmin), e.std, e.rows, id); !errors.Is(err, errcode.Internal) {
		t.Errorf("PurgeNow err = %v, want Internal", err)
	}
	if _, err := standard.PartialBulkPurgeNow(actor(rbac.Superadmin), e.std, e.rows, []widgetID{id}); !errors.Is(err, errcode.Internal) {
		t.Errorf("PartialBulkPurgeNow err = %v, want Internal", err)
	}
	if r, _ := e.present(t, id); !r {
		t.Error("the row went")
	}
}

func TestPurgeNowWithoutPermissionIsRefusedAndKeepsTheRow(t *testing.T) {
	e := newEnv(t)
	id := e.add(t, "kept")

	_, err := standard.PurgeNow(actor(rbac.User), e.std, e.rows, id)
	if !errors.Is(err, errcode.Forbidden) {
		t.Errorf("err = %v, want Forbidden", err)
	}
	if r, n := e.present(t, id); !r || !n {
		t.Errorf("after a refused purge: row=%v node=%v, want both kept", r, n)
	}
}

func TestPurgeNowConflictKeepsTheRowAndTheNode(t *testing.T) {
	e := newEnv(t)
	id := e.add(t, "busy")
	e.busy(t, id)

	_, err := standard.PurgeNow(actor(rbac.Superadmin), e.std, e.rows, id)
	if !errors.Is(err, errcode.Conflict) {
		t.Errorf("err = %v, want Conflict from the foreign key", err)
	}
	if r, n := e.present(t, id); !r || !n {
		t.Errorf("after a conflict: row=%v node=%v, want both kept", r, n)
	}
}

func TestPartialBulkPurgeNowDeletesTheRowsThatSucceed(t *testing.T) {
	e := newEnv(t)
	a, b, busy := e.add(t, "a"), e.add(t, "b"), e.add(t, "busy")
	missing := newWidgetID()
	e.busy(t, busy)

	res, err := standard.PartialBulkPurgeNow(actor(rbac.Superadmin), e.std, e.rows, []widgetID{a, missing, busy, b})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 2 || res.Successes[0] != "a" || res.Successes[1] != "b" {
		t.Errorf("successes = %v, want [a b]", res.Successes)
	}
	failed := map[widgetID]error{}
	for _, f := range res.Failed {
		failed[f.ID] = f.Err
	}
	if len(failed) != 2 || !errors.Is(failed[missing], errcode.NotFound) || !errors.Is(failed[busy], errcode.Conflict) {
		t.Errorf("failed = %v, want NotFound for the missing row and Conflict for the busy one", failed)
	}
	for _, id := range []widgetID{a, b} {
		if r, n := e.present(t, id); r || n {
			t.Errorf("purged row %s: row=%v node=%v, want both gone", id, r, n)
		}
	}
	if r, n := e.present(t, busy); !r || !n {
		t.Errorf("busy row: row=%v node=%v, want both kept", r, n)
	}
}

func TestPartialBulkPurgeNowWithoutPermissionRefusesEachRow(t *testing.T) {
	e := newEnv(t)
	id := e.add(t, "kept")

	res, err := standard.PartialBulkPurgeNow(actor(rbac.User), e.std, e.rows, []widgetID{id})
	if err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 || !errors.Is(res.Failed[0].Err, errcode.Forbidden) {
		t.Fatalf("result = %+v, %v, want the row in Failed with Forbidden", res, err)
	}
	if r, n := e.present(t, id); !r || !n {
		t.Errorf("after a refused purge: row=%v node=%v, want both kept", r, n)
	}
}

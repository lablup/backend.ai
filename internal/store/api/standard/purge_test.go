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
	"github.com/lablup/backend.ai/internal/domain/domain"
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

// probeRows is a table with no state that borrows the domain entity type: the id column of
// purge_probe is the id of a domain node.
type probeRows struct{}

func (probeRows) Type() entity.Type { return domain.Type() }

func (probeRows) Ops() standard.Ops {
	op := func(p rbac.Permission, name string) rbac.Operation {
		return rbac.Operation{EntityType: domain.Type(), Permission: p, ActionName: name, CodeOperation: errcode.Purge}
	}
	return standard.Ops{
		Purge:            rbac.SingleOp{Operation: op(rbac.PermissionHardDelete, "purge_probe")},
		PartialBulkPurge: rbac.BulkOp{Operation: op(rbac.PermissionHardDelete, "partial_bulk_purge_probes")},
	}
}

func (probeRows) ValidateIDs(errcode.Operation, []entity.DomainID) error { return nil }

func (probeRows) Read(ctx context.Context, tx pgx.Tx, id entity.DomainID, op errcode.Operation) (string, error) {
	return probeResult(probeRow(ctx, tx, `SELECT name FROM purge_probe WHERE id = $1`, id), op)
}

func (probeRows) Lock(ctx context.Context, tx pgx.Tx, id entity.DomainID, op errcode.Operation) (string, error) {
	return probeResult(probeRow(ctx, tx, `SELECT name FROM purge_probe WHERE id = $1 FOR UPDATE`, id), op)
}

type probeFound struct {
	name string
	err  error
}

func probeRow(ctx context.Context, tx pgx.Tx, sql string, id entity.DomainID) probeFound {
	var f probeFound
	f.err = tx.QueryRow(ctx, sql, id.UUID()).Scan(&f.name)
	return f
}

func probeResult(f probeFound, op errcode.Operation) (string, error) {
	if errors.Is(f.err, pgx.ErrNoRows) {
		return "", errcode.NewEntity(domain.Type(), op, errcode.NotFound)
	}
	return f.name, f.err
}

func (r probeRows) PurgeRow(id entity.DomainID) row.Purger {
	return probePurge{id: id}
}

type probePurge struct {
	id entity.DomainID
}

func (p probePurge) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	tag, err := tx.Exec(ctx, `DELETE FROM purge_probe WHERE id = $1`, p.id.UUID())
	if err != nil {
		return false, db.TranslateError(err, domain.Type(), errcode.Purge)
	}
	return tag.RowsAffected() > 0, nil
}

func (p probePurge) Target() entity.RuntimeID { return p.id.Runtime() }

func (probePurge) Guards() []row.Guard { return nil }

func (probePurge) Conflicts() []row.Conflict { return nil }

type discard struct{}

func (discard) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type env struct {
	pool *pgxpool.Pool
	std  standard.Env
	rows probeRows
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), `CREATE TABLE purge_probe (id uuid PRIMARY KEY, name text NOT NULL);
		CREATE TABLE purge_probe_child (id uuid PRIMARY KEY, probe_id uuid NOT NULL REFERENCES purge_probe (id))`); err != nil {
		t.Fatal(err)
	}
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	return &env{
		pool: pool,
		rows: probeRows{},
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

// add inserts a probe row and its graph node.
func (e *env) add(t *testing.T, name string) entity.DomainID {
	t.Helper()
	id := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO purge_probe (id, name) VALUES ($1, $2)`, id.UUID(), name); err != nil {
		t.Fatal(err)
	}
	err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error { return e.std.Graph.ProvisionGlobal(t.Context(), tx, id.Runtime()) })
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// busy makes a row of purge_probe_child name the probe row: the foreign key refuses its delete.
func (e *env) busy(t *testing.T, id entity.DomainID) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO purge_probe_child (id, probe_id) VALUES ($1, $2)`, uuid.Must(uuid.NewV7()), id.UUID()); err != nil {
		t.Fatal(err)
	}
}

// present reports the rows of the probe table and of the graph node of id.
func (e *env) present(t *testing.T, id entity.DomainID) (rowFound, nodeFound bool) {
	t.Helper()
	err := e.pool.QueryRow(t.Context(), `SELECT
		EXISTS (SELECT 1 FROM purge_probe WHERE id = $1),
		EXISTS (SELECT 1 FROM virtual_entities WHERE entity_type = 'domain' AND entity_id = $1)`, id.UUID()).Scan(&rowFound, &nodeFound)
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
	missing := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))

	_, err := standard.PurgeNow(actor(rbac.Superadmin), e.std, e.rows, missing)
	if !errors.Is(err, errcode.NotFound) {
		t.Errorf("err = %v, want NotFound", err)
	}
}

func TestPurgeNowWithoutPermissionOfAMissingRowIsForbidden(t *testing.T) {
	e := newEnv(t)
	missing := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))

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
	if _, err := standard.PartialBulkPurgeNow(actor(rbac.Superadmin), e.std, e.rows, []entity.DomainID{id}); !errors.Is(err, errcode.Internal) {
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
	missing := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	e.busy(t, busy)

	res, err := standard.PartialBulkPurgeNow(actor(rbac.Superadmin), e.std, e.rows, []entity.DomainID{a, missing, busy, b})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 2 || res.Successes[0] != "a" || res.Successes[1] != "b" {
		t.Errorf("successes = %v, want [a b]", res.Successes)
	}
	failed := map[entity.DomainID]error{}
	for _, f := range res.Failed {
		failed[f.ID] = f.Err
	}
	if len(failed) != 2 || !errors.Is(failed[missing], errcode.NotFound) || !errors.Is(failed[busy], errcode.Conflict) {
		t.Errorf("failed = %v, want NotFound for the missing row and Conflict for the busy one", failed)
	}
	for _, id := range []entity.DomainID{a, b} {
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

	res, err := standard.PartialBulkPurgeNow(actor(rbac.User), e.std, e.rows, []entity.DomainID{id})
	if err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 || !errors.Is(res.Failed[0].Err, errcode.Forbidden) {
		t.Fatalf("result = %+v, %v, want the row in Failed with Forbidden", res, err)
	}
	if r, n := e.present(t, id); !r || !n {
		t.Errorf("after a refused purge: row=%v node=%v, want both kept", r, n)
	}
}

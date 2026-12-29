package pipeline_test

import (
	"context"
	"errors"
	"net/netip"
	"slices"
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
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

var ErrBody = errors.New("the body failed")
var ErrAudit = errors.New("the audit write failed")

// grants is the PermissionReader of the tests: the bits each entity and scope hold for a
// user. An id it does not name holds none. failWith makes both reads fail.
type grants struct {
	owned    map[entity.RuntimeID]rbac.Permission
	governed map[entity.RuntimeID]rbac.Permission
	// governedBy, when set, gives the bits of a scope for the entity type asked in the
	// ScopeQuery, and a type it does not name holds none. governedTypes keeps the types asked.
	governedBy    map[entity.Type]map[entity.RuntimeID]rbac.Permission
	governedTypes []entity.Type
	failWith      error
}

func (g *grants) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	if g.failWith != nil {
		return nil, g.failWith
	}
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	for _, id := range ids {
		out[id] = g.owned[id]
	}
	return out, nil
}

func (g *grants) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	if g.failWith != nil {
		return nil, g.failWith
	}
	g.governedTypes = append(g.governedTypes, q.Type)
	bits := g.governed
	if g.governedBy != nil {
		bits = g.governedBy[q.Type]
	}
	out := make(map[entity.RuntimeID]rbac.Permission, len(q.Scopes))
	for _, s := range q.Scopes {
		out[s] = bits[s]
	}
	return out, nil
}

// recorder keeps the entries it is given and passes them to the audit store. failWith
// makes it fail before the store.
type recorder struct {
	inner    audit.Recorder
	entries  []audit.Entry
	failWith error
}

func (r *recorder) Record(ctx context.Context, tx pgx.Tx, e audit.Entry) error {
	if r.failWith != nil {
		return r.failWith
	}
	if err := r.inner.Record(ctx, tx, e); err != nil {
		return err
	}
	r.entries = append(r.entries, e)
	return nil
}

// testDB is the migrated database the subtests of one test share.
// The subtests run one at a time, so no t.Parallel: a harness takes every audit_logs row
// written after it was made as its own, and permission_write_position is one row.
type testDB struct{ pool *pgxpool.Pool }

func newTestDB(t *testing.T) testDB {
	t.Helper()
	return testDB{pool: dbtest.New(t)}
}

// harness is the environment of a test: a schema of its own with a table probe that the
// bodies write to, the audit store behind a recorder and a reader the test grants through.
// The pool finds the tables of the test in that schema and the migrated ones in public.
type harness struct {
	pool   *pgxpool.Pool
	rec    *recorder
	grants *grants
	global entity.RuntimeID
	env    pipeline.Env
	// earlierLogs are the ids of the audit_logs rows written before the harness was made.
	earlierLogs []uuid.UUID
}

// newHarness is a harness on a database no other harness uses.
func newHarness(t *testing.T) *harness {
	t.Helper()
	return newTestDB(t).harness(t)
}

func (d testDB) harness(t *testing.T) *harness {
	t.Helper()
	schema := pgx.Identifier{"h_" + newV7String()}.Sanitize()
	if _, err := d.pool.Exec(t.Context(), `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	cfg := d.pool.Config()
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ", public"
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(t.Context(), `CREATE TABLE probe (v text PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	var earlierLogs []uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT COALESCE(array_agg(id), '{}') FROM audit_logs`).Scan(&earlierLogs); err != nil {
		t.Fatal(err)
	}
	rec := &recorder{inner: newRecorder(t)}
	g := &grants{owned: map[entity.RuntimeID]rbac.Permission{}, governed: map[entity.RuntimeID]rbac.Permission{}}
	global := entity.RuntimeID{Type: rbacstore.GlobalType, UUID: uuid.Must(uuid.NewV7())}
	return &harness{
		pool: pool, rec: rec, grants: g, global: global, earlierLogs: earlierLogs,
		env: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(g, rbacstore.Singletons{Global: global}), Audit: rec, Positions: writepos.New()},
	}
}

// writes returns the values the bodies left in the table, sorted.
func (h *harness) writes(t *testing.T) []string {
	t.Helper()
	rows, err := h.pool.Query(t.Context(), `SELECT v FROM probe ORDER BY v`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// write is a body that writes v. It fails after the write when fail is true.
func write(v string, fail bool) bodyFn[string] {
	return func(ctx context.Context, tx pgx.Tx) (string, error) {
		if _, err := tx.Exec(ctx, `INSERT INTO probe (v) VALUES ($1)`, v); err != nil {
			return "", err
		}
		if fail {
			return "", ErrBody
		}
		return v, nil
	}
}

const (
	testRequestID = "request-1"
	testClientIP  = "192.0.2.7"
)

// ctxOf is the context of a request of a user with the role.
func ctxOf(role rbac.SystemRole) context.Context {
	return ctxOfUser(role, entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())))
}

func ctxOfUser(role rbac.SystemRole, user entity.UserID) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), testRequestID)
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr(testClientIP))
	return withUser(ctx, requestctx.ActorUser{ID: user, Role: role})
}

func newID() entity.DomainID { return entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())) }

func op() rbac.Operation {
	return rbac.Operation{EntityType: "domain", Permission: rbac.PermissionUpdate, ActionName: "update_domain", CodeOperation: errcode.Update}
}

func wantCode(t *testing.T, err error, want string) {
	t.Helper()
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != want {
		t.Fatalf("got %v, want the error code %s", err, want)
	}
}

func wantResults(t *testing.T, h *harness, want ...audit.Result) {
	t.Helper()
	got := make([]audit.Result, len(h.rec.entries))
	for i, e := range h.rec.entries {
		got[i] = e.Result
	}
	if !slices.Equal(got, want) {
		t.Fatalf("audit results = %v, want %v", got, want)
	}
}

func wantWrites(t *testing.T, h *harness, want ...string) {
	t.Helper()
	if got := h.writes(t); !slices.Equal(got, want) {
		t.Fatalf("writes = %v, want %v", got, want)
	}
}

func wantTargets(t *testing.T, e audit.Entry, want ...entity.RuntimeID) {
	t.Helper()
	if !slices.Equal(e.Targets, want) {
		t.Fatalf("targets = %v, want %v", e.Targets, want)
	}
}

func wantScopes(t *testing.T, e audit.Entry, want ...entity.RuntimeID) {
	t.Helper()
	if !slices.Equal(e.Scopes, want) {
		t.Fatalf("scopes = %v, want %v", e.Scopes, want)
	}
}

func domainRuntime(v string) entity.RuntimeID {
	return entity.RuntimeID{Type: "domain", UUID: uuid.MustParse(v)}
}

func newV7String() string { return uuid.Must(uuid.NewV7()).String() }

// withUser returns a context with a user actor that requested and runs as u.
func withUser(ctx context.Context, u requestctx.ActorUser) context.Context {
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

package domainstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	domainstore "github.com/lablup/backend.ai/internal/store/api/domain"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/wakeup"
)

// recorder writes the audit entries into the table audit_probe with the transaction of
// the operation, so a test sees whether they commit with it. failWith makes it fail.
type recorder struct {
	failWith error
}

func (r *recorder) Record(ctx context.Context, tx pgx.Tx, e audit.Entry) error {
	if r.failWith != nil {
		return r.failWith
	}
	targets := make([]string, len(e.Targets))
	for i, t := range e.Targets {
		targets[i] = string(t.Type) + ":" + t.UUID.String()
	}
	msg := ""
	if e.Err != nil {
		msg = e.Err.Error()
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit_probe (action_name, kind, result, targets, error) VALUES ($1, $2, $3, $4, $5)`,
		e.Operation.ActionName, string(e.Kind), int(e.Result), targets, msg)
	return err
}

type auditRow struct {
	action  string
	kind    string
	result  audit.Result
	targets []string
	err     string
}

type env struct {
	pool  *pgxpool.Pool
	store *domainstore.Store
	wake  *wakeup.Notifier
	rec   *recorder
	admin context.Context
	user  context.Context
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func newEnv(t *testing.T) *env { return newEnvWith(t, nil) }

// newEnvWith is newEnv with a standby: a pool on another database that the replay record
// says replayed the position 100.
func newEnvWith(t *testing.T, standby *pgxpool.Pool) *env {
	t.Helper()
	return newEnvWithReader(t, standby, rbacstore.NewReader())
}

// fixedReader is a PermissionReader that gives each entity of its map the bits it names and
// no entity anything else, so a test sets the bits of one end of a relation.
type fixedReader map[entity.RuntimeID]rbac.Permission

func (r fixedReader) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	for _, id := range ids {
		out[id] = r[id]
	}
	return out, nil
}

func (fixedReader) Governed(context.Context, pgx.Tx, requestctx.ActorUser, rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, nil
}

// newEnvWithReader is newEnvWith with the reader the gate decides by.
func newEnvWithReader(t *testing.T, standby *pgxpool.Pool, reader rbacstore.PermissionReader) *env {
	t.Helper()
	pool := dbtest.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `CREATE TABLE audit_probe (
		id bigserial PRIMARY KEY, action_name text NOT NULL, kind text NOT NULL, result int NOT NULL, targets text[] NOT NULL, error text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	pools := db.NewPools(pool, nil, nil, "")
	if standby != nil {
		replay := db.NewReplay(time.Hour, nil)
		replay.Observe(100, 0)
		pools = db.NewPools(pool, standby, replay, "standby")
	}
	e := &env{pool: pool, rec: &recorder{}, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
	e.buildStore(t, pools, reader)
	return e
}

// buildStore sets the store of e on its pool; building it writes nothing.
func (e *env) buildStore(t *testing.T, pools *db.Pools, reader rbacstore.PermissionReader) {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	wake, err := wakeup.New(e.pool, wakeup.Options{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := domainstore.New(domainstore.Deps{
		Pipeline: pipeline.Env{Pools: pools, Gate: rbacstore.NewGate(reader, singletons), Audit: e.rec, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.store, e.wake = store, wake
}

// addPreset adds a role preset of the domain entity type.
func (e *env) addPreset(t *testing.T, name string, perms map[string][]int16) {
	t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(),
		`INSERT INTO role_presets (name, scope_type, auto_assign) VALUES ($1, 'domain', true) RETURNING id`, name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	for entityType, bits := range perms {
		for _, bit := range bits {
			if _, err := e.pool.Exec(t.Context(),
				`INSERT INTO role_permission_presets (role_preset_id, entity_type, permission) VALUES ($1, $2, $3)`,
				id, entityType, bit); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// create makes a domain as the superadmin.
func (e *env) create(t *testing.T, name string) domain.Domain {
	t.Helper()
	n, err := entity.ParseDomainName(name)
	if err != nil {
		t.Fatalf("name %s: %v", name, err)
	}
	d, err := e.store.Create(e.admin, domain.CreateInput{Name: n})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return d
}

// life is the lifetime a test puts a domain in: purged is a purge request on a soft deleted
// domain.
type life string

const (
	lifeReady   life = "ready"
	lifeDeleted life = "deleted"
	lifePurged  life = "purged"
)

// lifeOf reads the lifetime of a domain.
func lifeOf(d domain.Domain) life {
	if d.DesiredState == lifecycle.DesiredPurged {
		return lifePurged
	}
	return life(d.State)
}

// setLife moves a domain to a lifetime through the store, in the order the lifecycle
// allows.
func (e *env) setLife(t *testing.T, id entity.DomainID, to life) {
	t.Helper()
	steps := map[life][]func(context.Context, entity.DomainID) (domain.Domain, error){
		lifeReady:   {},
		lifeDeleted: {e.store.SoftDelete},
		lifePurged:  {e.store.SoftDelete, e.store.Purge},
	}
	for _, step := range steps[to] {
		if _, err := step(e.admin, id); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *env) audits(t *testing.T) []auditRow {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT action_name, kind, result, targets, error FROM audit_probe ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (auditRow, error) {
		var a auditRow
		var res int
		err := r.Scan(&a.action, &a.kind, &res, &a.targets, &a.err)
		a.result = audit.Result(res)
		return a, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type historyRow struct {
	targetType string
	category   string
	from       *string
	to         string
	actorType  *string
	actorID    *uuid.UUID
	result     string
	attempts   int
}

// notCreation selects the history rows of a request: every row but the first state a creation
// records.
const notCreation = `NOT (category = 'state' AND from_state IS NULL)`

// history returns the rows of the changes after the creation of the domain, oldest first.
func (e *env) history(t *testing.T, id entity.DomainID) []historyRow {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT target_type, category, from_state, to_state, actor_type, actor_id, result, attempts
		FROM transition_history WHERE target_id = $1 AND NOT (category = 'state' AND from_state IS NULL) ORDER BY created_at, id`, id.UUID())
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (historyRow, error) {
		var h historyRow
		err := r.Scan(&h.targetType, &h.category, &h.from, &h.to, &h.actorType, &h.actorID, &h.result, &h.attempts)
		return h, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type storedRow struct {
	desired   string // empty while there is no request
	state     string
	deleted   bool
	deletedAt time.Time
	updatedAt time.Time
}

// life reads the lifetime of the row.
func (r storedRow) life() life {
	if r.desired == "purged" {
		return lifePurged
	}
	return life(r.state)
}

func (e *env) stored(t *testing.T, id entity.DomainID) storedRow {
	t.Helper()
	var r storedRow
	var deletedAt *time.Time
	err := e.pool.QueryRow(t.Context(),
		`SELECT COALESCE(desired_state, ''), state, deleted_at, updated_at FROM domains WHERE id = $1`, id.UUID()).
		Scan(&r.desired, &r.state, &deletedAt, &r.updatedAt)
	if err != nil {
		t.Fatal(err)
	}
	if deletedAt != nil {
		r.deleted, r.deletedAt = true, *deletedAt
	}
	return r
}

func (e *env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var ec *errcode.Error
	if !errors.As(err, &ec) || ec.Code() != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
}

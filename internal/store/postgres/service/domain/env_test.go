package domainstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres/audit"
	"github.com/lablup/backend.ai/internal/store/postgres/graph"
	"github.com/lablup/backend.ai/internal/store/postgres/history"
	rbacstore "github.com/lablup/backend.ai/internal/store/postgres/rbac"
	domainstore "github.com/lablup/backend.ai/internal/store/postgres/service/domain"
)

// noReader is the PermissionReader of a Gate that decides by the system role alone.
type noReader struct{}

func (noReader) Owned(context.Context, pgx.Tx, rbac.Principal, []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, errors.New("the reader must not be called")
}

func (noReader) Governed(context.Context, pgx.Tx, rbac.Principal, rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, errors.New("the reader must not be called")
}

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
	_, err := tx.Exec(ctx, `INSERT INTO audit_probe (action_name, result, targets, error) VALUES ($1, $2, $3, $4)`,
		e.Operation.ActionName, int(e.Result), targets, msg)
	return err
}

type auditRow struct {
	action  string
	result  audit.Result
	targets []string
	err     string
}

type env struct {
	pool  *pgxpool.Pool
	store *domainstore.Store
	rec   *recorder
	admin context.Context
	user  context.Context
}

func principalCtx(role rbac.SystemRole) context.Context {
	return rbac.WithPrincipal(context.Background(), rbac.Principal{
		UserID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())),
		Role:   role,
	})
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `CREATE TABLE audit_probe (
		id bigserial PRIMARY KEY, action_name text NOT NULL, result int NOT NULL, targets text[] NOT NULL, error text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	store, err := domainstore.New(domainstore.Deps{
		Pool:    pool,
		Gate:    rbacstore.NewGate(noReader{}),
		Audit:   rec,
		Graph:   graph.New(),
		History: history.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &env{pool: pool, store: store, rec: rec, admin: principalCtx(rbac.Superadmin), user: principalCtx(rbac.User)}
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

// setDesired moves a domain to a desired state through the store, in the order the
// lifecycle allows.
func (e *env) setDesired(t *testing.T, id entity.DomainID, to domain.DesiredState) {
	t.Helper()
	steps := map[domain.DesiredState][]func(context.Context, entity.DomainID) (domain.Domain, error){
		domain.DesiredReady:   {},
		domain.DesiredDeleted: {e.store.SoftDelete},
		domain.DesiredPurged:  {e.store.SoftDelete, e.store.Purge},
	}
	for _, step := range steps[to] {
		if _, err := step(e.admin, id); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *env) audits(t *testing.T) []auditRow {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT action_name, result, targets, error FROM audit_probe ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (auditRow, error) {
		var a auditRow
		var res int
		err := r.Scan(&a.action, &res, &a.targets, &a.err)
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

func (e *env) history(t *testing.T, id entity.DomainID) []historyRow {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT target_type, category, from_state, to_state, actor_type, actor_id, result, attempts
		FROM transition_history WHERE target_id = $1 ORDER BY created_at, id`, id.UUID())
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
	desired   string
	state     string
	deleted   bool
	deletedAt time.Time
	updatedAt time.Time
	isActive  bool
	status    string
}

func (e *env) stored(t *testing.T, id entity.DomainID) storedRow {
	t.Helper()
	var r storedRow
	var deletedAt *time.Time
	err := e.pool.QueryRow(t.Context(),
		`SELECT desired_state, state, deleted_at, updated_at, is_active, status FROM domains WHERE id = $1`, id.UUID()).
		Scan(&r.desired, &r.state, &deletedAt, &r.updatedAt, &r.isActive, &r.status)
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

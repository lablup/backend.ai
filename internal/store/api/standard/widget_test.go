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
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// The widget entity is the test table of the standard operations; it uses no entity package.

const widgetType entity.Type = "widget"

type widgetKind struct{}

func (widgetKind) Type() entity.Type { return widgetType }

type widgetID = entity.ID[widgetKind]

func newWidgetID() widgetID { return entity.NewID[widgetKind](uuid.Must(uuid.NewV7())) }

type widget struct {
	Name, State, Desired string
}

const widgetColumns = `name, state, COALESCE(desired_state, '')`

type widgetRows struct{}

func (widgetRows) Type() entity.Type { return widgetType }

func widgetOp(p rbac.Permission, code errcode.Operation, action string) rbac.Operation {
	return rbac.Operation{EntityType: widgetType, Permission: p, ActionName: action, CodeOperation: code}
}

func (widgetRows) Ops() standard.Ops {
	single := func(p rbac.Permission, c errcode.Operation, a string) rbac.SingleOp {
		return rbac.SingleOp{Operation: widgetOp(p, c, a)}
	}
	bulk := func(p rbac.Permission, c errcode.Operation, a string) rbac.BulkOp {
		return rbac.BulkOp{Operation: widgetOp(p, c, a)}
	}
	return standard.Ops{
		Get:                   single(rbac.PermissionRead, errcode.Read, "get_widget"),
		Update:                single(rbac.PermissionUpdate, errcode.Update, "update_widget"),
		SoftDelete:            single(rbac.PermissionSoftDelete, errcode.SoftDelete, "delete_widget"),
		Restore:               single(rbac.PermissionSoftDelete, errcode.Restore, "restore_widget"),
		Purge:                 single(rbac.PermissionHardDelete, errcode.Purge, "purge_widget"),
		BulkGet:               bulk(rbac.PermissionRead, errcode.Read, "bulk_get_widgets"),
		PartialBulkUpdate:     bulk(rbac.PermissionUpdate, errcode.Update, "partial_bulk_update_widgets"),
		PartialBulkSoftDelete: bulk(rbac.PermissionSoftDelete, errcode.SoftDelete, "partial_bulk_delete_widgets"),
		PartialBulkRestore:    bulk(rbac.PermissionSoftDelete, errcode.Restore, "partial_bulk_restore_widgets"),
		PartialBulkPurge:      bulk(rbac.PermissionHardDelete, errcode.Purge, "partial_bulk_purge_widgets"),
	}
}

// ValidateIDs rejects the zero id, so a test can see that a rejected list writes nothing.
func (widgetRows) ValidateIDs(op errcode.Operation, ids []widgetID) error {
	for _, id := range ids {
		if id.IsZero() {
			return errcode.NewEntity(widgetType, op, errcode.InvalidInput)
		}
	}
	return nil
}

func scanWidget(r pgx.Row) (widget, bool, error) {
	var w widget
	err := r.Scan(&w.Name, &w.State, &w.Desired)
	if errors.Is(err, pgx.ErrNoRows) {
		return widget{}, false, nil
	}
	return w, err == nil, err
}

func (widgetRows) Read(ctx context.Context, tx pgx.Tx, id widgetID, op errcode.Operation) (widget, error) {
	w, found, err := scanWidget(tx.QueryRow(ctx, `SELECT `+widgetColumns+` FROM widgets WHERE id = $1`, id.UUID()))
	if err != nil {
		return widget{}, err
	}
	if !found {
		return widget{}, errcode.NewEntity(widgetType, op, errcode.NotFound)
	}
	return w, nil
}

// widgetChange is a row.Updater: it writes set on a row that passes allowed and does not
// pass done. A change with no done writes every row that passes allowed. $1 is the id and
// the rest are args. The conditions are those of the statements of the domain store.
type widgetChange struct {
	id                 widgetID
	op                 errcode.Operation
	set, done, allowed string
	args               []any
}

func (c widgetChange) Update(ctx context.Context, tx pgx.Tx) (row.Updated[widget], error) {
	args := append([]any{c.id.UUID()}, c.args...)
	where := c.allowed
	if c.done != "" {
		where += ` AND NOT (` + c.done + `)`
	}
	w, found, err := scanWidget(tx.QueryRow(ctx, `UPDATE widgets SET `+c.set+` WHERE id = $1 AND `+where+` RETURNING `+widgetColumns, args...))
	if c.done == "" || err != nil || found {
		if !found {
			return row.Updated[widget]{}, err
		}
		return row.Updated[widget]{Value: w, Change: row.Changed}, err
	}
	w, found, err = scanWidget(tx.QueryRow(ctx, `SELECT `+widgetColumns+` FROM widgets WHERE id = $1 AND (`+c.done+`)`, args...))
	if err != nil || !found {
		return row.Updated[widget]{}, err
	}
	return row.Updated[widget]{Value: w, Change: row.Unchanged}, nil
}

func (c widgetChange) Guards() []row.Guard { return []row.Guard{c} }

func (c widgetChange) Passes(ctx context.Context, tx pgx.Tx) (bool, error) {
	var refused bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM widgets WHERE id = $1 AND NOT (`+c.allowed+`))`, c.id.UUID()).Scan(&refused)
	return !refused, err
}

func (c widgetChange) Err() error { return errcode.NewEntity(widgetType, c.op, errcode.Conflict) }

func (widgetRows) SoftDeleteRow(id widgetID) row.Updater[widget] {
	return widgetChange{id: id, op: errcode.SoftDelete, set: `state = 'deleted'`, done: `state = 'deleted' AND desired_state IS NULL`,
		allowed: `state = 'ready' AND desired_state IS NULL`}
}

func (widgetRows) RestoreRow(id widgetID) row.Updater[widget] {
	return widgetChange{id: id, op: errcode.Restore, set: `state = 'ready'`, done: `state = 'ready'`,
		allowed: `state = 'deleted' AND desired_state IS NULL`}
}

func (widgetRows) RequestPurgeRow(id widgetID) row.PurgeRequester[widget] {
	return widgetChange{id: id, op: errcode.Purge, set: `desired_state = 'purged'`, done: `desired_state IS NOT DISTINCT FROM 'purged'`,
		allowed: `state = 'deleted' AND desired_state IS NULL`}
}

type widgetInput struct{ name *string }

func (in widgetInput) Validate() error {
	if in.name != nil && *in.name == "" {
		return errcode.NewEntity(widgetType, errcode.Update, errcode.InvalidInput)
	}
	return nil
}

func (in widgetInput) IsEmpty() bool { return in.name == nil }

type widgetItem struct {
	id widgetID
	in widgetInput
}

func (i widgetItem) ItemID() widgetID       { return i.id }
func (i widgetItem) ItemInput() widgetInput { return i.in }

func (widgetRows) Updatable(cur widget) error {
	if cur.Desired != "" || cur.State == "purging" {
		return errcode.NewEntity(widgetType, errcode.Update, errcode.Conflict)
	}
	return nil
}

func (widgetRows) UpdateRow(id widgetID, in widgetInput) row.Updater[widget] {
	return widgetChange{id: id, op: errcode.Update, set: `name = $2`,
		allowed: `desired_state IS NULL AND state <> 'purging'`, args: []any{*in.name}}
}

// notified counts the wake-ups of the widget type.
type notified struct{ n int }

func (w *notified) Notify(t entity.Type) {
	if t == widgetType {
		w.n++
	}
}

type widgetEnv struct {
	pool                     *pgxpool.Pool
	std                      standard.Env
	editor, reader, stranger context.Context
	scopeNode                uuid.UUID
}

func userContext(id uuid.UUID) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](id), Role: rbac.User}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func (e *widgetEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e *widgetEnv) one(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func createWidgets(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `CREATE TABLE widgets (id uuid PRIMARY KEY, name text NOT NULL, state text NOT NULL,
		desired_state text, created_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
}

// newWidgetEnv makes the table and a project scope whose roles give the editor every bit on
// widgets and the reader READ.
func newWidgetEnv(t *testing.T) *widgetEnv {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	e := &widgetEnv{pool: pool, std: standard.Env{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: audit.New(), Positions: writepos.New()},
		History:  history.New(),
	}}
	createWidgets(t, pool)
	// The graph and the write positions name a user by id only.
	e.exec(t, `ALTER TABLE user_write_positions DROP CONSTRAINT fk_user_write_positions_user_id_users`)
	e.exec(t, `ALTER TABLE role_user_relations DROP CONSTRAINT fk_role_user_relations_user_id_users`)
	scope := uuid.Must(uuid.NewV7())
	e.scopeNode = e.one(t, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('project', $1) RETURNING id`, scope)
	e.exec(t, `INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id) VALUES ($1, $1)`, e.scopeNode)
	user := func(name string, bits ...rbac.Permission) context.Context {
		id := uuid.Must(uuid.NewV7())
		role := e.one(t, `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', 'project', $2) RETURNING id`, name, scope)
		for _, b := range bits {
			e.exec(t, `INSERT INTO permissions (role_id, entity_type, permission) VALUES ($1, $2, $3)`, role, string(widgetType), int16(b))
		}
		e.exec(t, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, id, role)
		return userContext(id)
	}
	e.editor = user("editor", rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionSoftDelete, rbac.PermissionHardDelete)
	e.reader = user("reader", rbac.PermissionRead)
	e.stranger = userContext(uuid.Must(uuid.NewV7()))
	return e
}

// seed is the start of a widget: "" state means no row (a node the gate passes).
type seed struct {
	state, desired string
	ungranted      bool
}

// add inserts the node of a widget, its row when the seed has a state, and the own edge of
// the scope unless ungranted. The name is "old".
func (e *widgetEnv) add(t *testing.T, s seed) widgetID {
	t.Helper()
	id := newWidgetID()
	node := e.one(t, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`, string(widgetType), id.UUID())
	if !s.ungranted {
		e.exec(t, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, false)`, e.scopeNode, node)
	}
	if s.state != "" {
		e.exec(t, `INSERT INTO widgets (id, name, state, desired_state) VALUES ($1, 'old', $2, NULLIF($3, ''))`, id.UUID(), s.state, s.desired)
	}
	return id
}

func (e *widgetEnv) lines(t *testing.T, sql string, args ...any) []string {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), sql, args...)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// stored is the row of id as "name state desired", or "none".
func (e *widgetEnv) stored(t *testing.T, id widgetID) string {
	t.Helper()
	got := e.lines(t, `SELECT concat_ws(' ', name, state, desired_state) FROM widgets WHERE id = $1`, id.UUID())
	if len(got) == 0 {
		return "none"
	}
	return got[0]
}

// transitions is the history of id as "category from>to".
func (e *widgetEnv) transitions(t *testing.T, id widgetID) []string {
	t.Helper()
	return e.lines(t, `SELECT category || ' ' || COALESCE(from_state, '') || '>' || to_state FROM transition_history
		WHERE target_type = 'widget' AND target_id = $1 ORDER BY created_at, id`, id.UUID())
}

// audits is the audit entries of id as "kind action status".
func (e *widgetEnv) audits(t *testing.T, id widgetID) []string {
	t.Helper()
	return e.lines(t, `SELECT concat_ws(' ', action_kind, action_name, status) FROM audit_logs
		WHERE entity_type = 'widget' AND entity_id = $1 ORDER BY created_at, id`, id.UUID())
}

// operationOf is the operation an error names, or "" for an error with none.
func operationOf(err error) errcode.Operation {
	var e *errcode.Error
	if errors.As(err, &e) {
		return e.Operation
	}
	return ""
}

func auditStatus(err error) string {
	switch {
	case err == nil:
		return "success"
	case errors.Is(err, errcode.Forbidden):
		return "denied"
	}
	return "error"
}

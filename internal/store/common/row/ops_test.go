package row_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/row"
)

// The expected graph rows follow the Python write ops on origin/main
// (ai.backend.manager.repositories.ops.v2: entity_write, relation/write, write_base):
//
//	create_entity              preconditions, insert, _provision, _created_in
//	create_role_managed_entity insert, _provision, _create_preset_roles, _created_in
//	purge_entity               conflicts, delete with guards, _teardown
//	create_relations           preconditions, insert, _govern(scope, target, READ),
//	                           _widen_share(target, scope, READ)
//	purge_relations            conflicts, delete, _ungovern, _narrow_share(READ), _unshare_if_empty

const itemType entity.Type = "project"

func newItemID() entity.RuntimeID {
	return entity.RuntimeID{Type: itemType, UUID: uuid.Must(uuid.NewV7())}
}

func scopeID() entity.RuntimeID {
	return entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
}

// addPreset adds an active role preset for the item type with the bits 1 and 2.
func addPreset(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	presetID := queryOne[uuid.UUID](t, pool,
		`INSERT INTO role_presets (name, role_name_template, scope_type) VALUES ('admin', '{{ scope.name }}-admin', $1) RETURNING id`, string(itemType))
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO role_permission_presets (role_preset_id, entity_type, permission) VALUES ($1, $2, 1), ($1, $2, 2)`,
		presetID, string(itemType)); err != nil {
		t.Fatal(err)
	}
}

func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), `DELETE FROM virtual_entities`); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`CREATE TABLE ops_item (
			id uuid PRIMARY KEY DEFAULT uuid_generate_v7(),
			name text NOT NULL,
			state text NOT NULL DEFAULT 'ready')`,
		`CREATE TABLE ops_child (item_id uuid NOT NULL)`,
		`CREATE TABLE ops_link (scope_id uuid NOT NULL, target_id uuid NOT NULL, PRIMARY KEY (scope_id, target_id))`,
	} {
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

func inTx(t *testing.T, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) error {
	t.Helper()
	return dbtest.InTx(t, pool, fn)
}

func mustTx(t *testing.T, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) {
	t.Helper()
	if err := inTx(t, pool, fn); err != nil {
		t.Fatal(err)
	}
}

func queryOne[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func countOf(t *testing.T, pool *pgxpool.Pool, table string) int {
	t.Helper()
	// The queries are spelled for tools/dbuses to read the tables.
	query, ok := map[string]string{
		"entity_membership_caps": "SELECT count(*) FROM entity_membership_caps",
		"entity_memberships":     "SELECT count(*) FROM entity_memberships",
		"ops_item":               "SELECT count(*) FROM ops_item",
		"ops_link":               "SELECT count(*) FROM ops_link",
		"roles":                  "SELECT count(*) FROM roles",
		"scope_bindings":         "SELECT count(*) FROM scope_bindings",
		"virtual_entities":       "SELECT count(*) FROM virtual_entities",
	}[table]
	if !ok {
		t.Fatalf("no count of %s", table)
	}
	return queryOne[int](t, pool, query)
}

func wantCounts(t *testing.T, pool *pgxpool.Pool, want map[string]int) {
	t.Helper()
	for table, n := range want {
		if got := countOf(t, pool, table); got != n {
			t.Errorf("%s = %d, want %d", table, got, n)
		}
	}
}

func provision(t *testing.T, pool *pgxpool.Pool, ids ...entity.RuntimeID) {
	t.Helper()
	mustTx(t, pool, func(tx pgx.Tx) error {
		for _, id := range ids {
			if err := graph.New().ProvisionGlobal(t.Context(), tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func nodeOf(t *testing.T, pool *pgxpool.Pool, id entity.RuntimeID) uuid.UUID {
	t.Helper()
	return queryOne[uuid.UUID](t, pool,
		`SELECT id FROM virtual_entities WHERE entity_type = $1 AND entity_id = $2`, string(id.Type), id.UUID)
}

// edge returns the capped flag of the entity_memberships row and whether it exists.
func edge(t *testing.T, pool *pgxpool.Pool, scope, member uuid.UUID) (capped, found bool) {
	t.Helper()
	err := pool.QueryRow(t.Context(),
		`SELECT capped FROM entity_memberships WHERE virtual_entity_id = $1 AND member_entity_id = $2`,
		scope, member).Scan(&capped)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return capped, true
}

// bound returns the cap of the scope_bindings row and whether it exists.
func bound(t *testing.T, pool *pgxpool.Pool, node, scope uuid.UUID) (permissionCap *int16, found bool) {
	t.Helper()
	err := pool.QueryRow(t.Context(),
		`SELECT permission_cap FROM scope_bindings WHERE virtual_entity_id = $1 AND scope_entity_id = $2`,
		node, scope).Scan(&permissionCap)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return permissionCap, true
}

func wantOwnAndGovern(t *testing.T, pool *pgxpool.Pool, scope, member entity.RuntimeID) {
	t.Helper()
	s, m := nodeOf(t, pool, scope), nodeOf(t, pool, member)
	if capped, ok := edge(t, pool, s, m); !ok || capped {
		t.Errorf("%s does not own %s: found=%v capped=%v", scope.Type, member.Type, ok, capped)
	}
	if c, ok := bound(t, pool, m, s); !ok || c != nil {
		t.Errorf("%s does not govern %s without a cap: found=%v cap=%v", scope.Type, member.Type, ok, c)
	}
}

type item struct {
	ID   uuid.UUID
	Name string
}

func (i item) key() entity.RuntimeID { return entity.RuntimeID{Type: itemType, UUID: i.ID} }

// calls records the order the functions of this package call a spec.
type calls struct{ names []string }

func (c *calls) add(name string) { c.names = append(c.names, name) }

func (c *calls) want(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(c.names, want) {
		t.Errorf("calls = %v, want %v", c.names, want)
	}
}

func (c *calls) precondition(name string, violated bool, err error) row.Precondition {
	return check{
		fn: func(context.Context, pgx.Tx) (bool, error) {
			c.add(name)
			return violated, nil
		},
		err: err,
	}
}

func (c *calls) guard(name string) row.Guard {
	return check{fn: func(context.Context, pgx.Tx) (bool, error) {
		c.add(name)
		return true, nil
	}}
}

// check is a Precondition, a Guard and a Conflict that runs fn and refuses with err.
type check struct {
	fn  func(context.Context, pgx.Tx) (bool, error)
	err error
}

func (c check) Violated(ctx context.Context, tx pgx.Tx) (bool, error) { return c.fn(ctx, tx) }
func (c check) Passes(ctx context.Context, tx pgx.Tx) (bool, error)   { return c.fn(ctx, tx) }
func (c check) Exists(ctx context.Context, tx pgx.Tx) (bool, error)   { return c.fn(ctx, tx) }
func (c check) Err() error                                            { return c.err }

// itemCreator is the spec of a row of ops_item that is an entity.
type itemCreator struct {
	log    *calls
	name   string
	scopes []entity.RuntimeID
	pre    []row.Precondition
}

func (s itemCreator) Insert(ctx context.Context, tx pgx.Tx) (item, error) {
	s.log.add("insert")
	var v item
	err := tx.QueryRow(ctx, `INSERT INTO ops_item (name) VALUES ($1) RETURNING id, name`, s.name).Scan(&v.ID, &v.Name)
	return v, err
}

func (s itemCreator) Target(v item) entity.RuntimeID    { return v.key() }
func (s itemCreator) CreatedIn(item) []entity.RuntimeID { return s.scopes }
func (s itemCreator) Preconditions() []row.Precondition { return s.pre }
func (s itemCreator) Template(v item) graph.RoleTemplate {
	return graph.RoleTemplate{ScopeName: v.Name}
}

func TestCreateChecksPreconditionsBeforeInsert(t *testing.T) {
	pool := newPool(t)
	errFirst, errSecond, errThird := errors.New("first"), errors.New("second"), errors.New("third")
	log := &calls{}
	spec := itemCreator{log: log, name: "a", pre: []row.Precondition{
		log.precondition("p1", false, errFirst),
		log.precondition("p2", true, errSecond),
		log.precondition("p3", true, errThird),
	}}

	err := inTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.Create(t.Context(), graph.New(), tx, spec)
		return err
	})

	if !errors.Is(err, errSecond) {
		t.Fatalf("got %v, want the error of the first violated precondition", err)
	}
	log.want(t, "p1", "p2")
	wantCounts(t, pool, map[string]int{"ops_item": 0, "virtual_entities": 0})
}

func TestCreateWritesNodeAndScopeRows(t *testing.T) {
	pool := newPool(t)
	a, b := scopeID(), scopeID()
	provision(t, pool, a, b)
	log := &calls{}
	spec := itemCreator{log: log, name: "a", scopes: []entity.RuntimeID{a, b}, pre: []row.Precondition{log.precondition("p1", false, nil)}}

	v, err := dbtest.InTxValue(t, pool, func(tx pgx.Tx) (item, error) {
		return row.Create(t.Context(), graph.New(), tx, spec)
	})
	if err != nil {
		t.Fatal(err)
	}

	log.want(t, "p1", "insert")
	self := nodeOf(t, pool, v.key())
	if capped, ok := edge(t, pool, self, self); !ok || capped {
		t.Errorf("self own: found=%v capped=%v", ok, capped)
	}
	if c, ok := bound(t, pool, self, self); !ok || c != nil {
		t.Errorf("self govern: found=%v cap=%v", ok, c)
	}
	wantOwnAndGovern(t, pool, a, v.key())
	wantOwnAndGovern(t, pool, b, v.key())
	// Two scope nodes and the item: 3 self rows and 2 scope rows of each kind.
	wantCounts(t, pool, map[string]int{"virtual_entities": 3, "entity_memberships": 5, "scope_bindings": 5, "roles": 0})
}

// recordingCreator is an itemCreator with a Record that counts the graph rows it sees.
type recordingCreator struct {
	itemCreator
	err   error
	nodes int
}

func (s *recordingCreator) Record(ctx context.Context, tx pgx.Tx, v item) error {
	s.log.add("record")
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM virtual_entities WHERE entity_id = $1`, v.ID).Scan(&s.nodes); err != nil {
		return err
	}
	return s.err
}

func TestCreateCallsRecordAfterGraphWrites(t *testing.T) {
	pool := newPool(t)
	scope := scopeID()
	provision(t, pool, scope)
	addPreset(t, pool)
	creates := map[string]func(context.Context, *graph.Writer, pgx.Tx, *recordingCreator) (item, error){
		"Create": func(ctx context.Context, g *graph.Writer, tx pgx.Tx, s *recordingCreator) (item, error) {
			return row.Create[item](ctx, g, tx, s)
		},
		"CreateWithRoles": func(ctx context.Context, g *graph.Writer, tx pgx.Tx, s *recordingCreator) (item, error) {
			return row.CreateWithRoles[item](ctx, g, tx, s)
		},
	}
	for name, create := range creates {
		t.Run(name, func(t *testing.T) {
			spec := &recordingCreator{itemCreator: itemCreator{log: &calls{}, name: "a", scopes: []entity.RuntimeID{scope}}}

			v, err := dbtest.InTxValue(t, pool, func(tx pgx.Tx) (item, error) {
				return create(t.Context(), graph.New(), tx, spec)
			})
			if err != nil {
				t.Fatal(err)
			}

			spec.log.want(t, "insert", "record")
			if spec.nodes != 1 {
				t.Errorf("graph nodes seen by Record = %d, want 1 (written before Record)", spec.nodes)
			}
			wantOwnAndGovern(t, pool, scope, v.key())
		})
	}
}

func TestCreateDoesNotCallRecordWhenGraphWriteFailsAndRollsBackWhenRecordFails(t *testing.T) {
	pool := newPool(t)
	errRecord := errors.New("record")
	missing := &recordingCreator{itemCreator: itemCreator{log: &calls{}, name: "a", scopes: []entity.RuntimeID{scopeID()}}}

	err := inTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.Create[item](t.Context(), graph.New(), tx, missing)
		return err
	})

	if !errors.Is(err, errcode.NotFound) {
		t.Fatalf("got %v, want NotFound", err)
	}
	missing.log.want(t, "insert")

	scope := scopeID()
	provision(t, pool, scope)
	failing := &recordingCreator{itemCreator: itemCreator{log: &calls{}, name: "b", scopes: []entity.RuntimeID{scope}}, err: errRecord}
	err = inTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.Create[item](t.Context(), graph.New(), tx, failing)
		return err
	})

	if !errors.Is(err, errRecord) {
		t.Fatalf("got %v, want the Record error", err)
	}
	wantCounts(t, pool, map[string]int{"ops_item": 0, "virtual_entities": 1})
}

func TestCreateWithMissingScopeIsNotFound(t *testing.T) {
	pool := newPool(t)
	spec := itemCreator{log: &calls{}, name: "a", scopes: []entity.RuntimeID{scopeID()}}

	err := inTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.Create(t.Context(), graph.New(), tx, spec)
		return err
	})

	if !errors.Is(err, errcode.NotFound) {
		t.Fatalf("got %v, want NotFound", err)
	}
	wantCounts(t, pool, map[string]int{"ops_item": 0, "virtual_entities": 0})
}

func TestCreateWithRolesWritesPresetRolesAndScopeRows(t *testing.T) {
	pool := newPool(t)
	scope := scopeID()
	provision(t, pool, scope)
	addPreset(t, pool)
	log := &calls{}
	spec := itemCreator{log: log, name: "proj", scopes: []entity.RuntimeID{scope}}

	v, err := dbtest.InTxValue(t, pool, func(tx pgx.Tx) (item, error) {
		return row.CreateWithRoles(t.Context(), graph.New(), tx, spec)
	})
	if err != nil {
		t.Fatal(err)
	}

	log.want(t, "insert")
	roleID := queryOne[uuid.UUID](t, pool, `SELECT id FROM roles WHERE name = 'proj-admin' AND scope_type = $1 AND scope_id = $2`, string(itemType), v.ID)
	role := entity.RuntimeID{Type: "role", UUID: roleID}
	// The item and the role own and govern themselves; the scope owns and governs the item;
	// the item owns and governs the role.
	wantOwnAndGovern(t, pool, v.key(), role)
	wantOwnAndGovern(t, pool, scope, v.key())
	if got := queryOne[int](t, pool, `SELECT sum(permission) FROM permissions WHERE role_id = $1`, roleID); got != 3 {
		t.Errorf("permission bits = %d, want 1+2 without the zero bit", got)
	}
	wantCounts(t, pool, map[string]int{"virtual_entities": 3, "entity_memberships": 3 + 2, "scope_bindings": 3 + 2})
}

// renameSpec is the Updater of a row of ops_item with two guards.
type renameSpec struct {
	id                uuid.UUID
	name              string
	errState, errName error
}

func (s renameSpec) Update(ctx context.Context, tx pgx.Tx) (row.Updated[item], error) {
	var v item
	err := tx.QueryRow(ctx,
		`UPDATE ops_item SET name = $2 WHERE id = $1 AND state = 'ready' AND name <> 'locked' RETURNING id, name`,
		s.id, s.name).Scan(&v.ID, &v.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return row.Updated[item]{}, nil
	}
	if err != nil {
		return row.Updated[item]{}, err
	}
	return row.Updated[item]{Value: v, Change: row.Changed}, nil
}

func (s renameSpec) Guards() []row.Guard {
	return []row.Guard{
		check{fn: s.passes(`state <> 'ready'`), err: s.errState},
		check{fn: s.passes(`name = 'locked'`), err: s.errName},
	}
}

func (s renameSpec) passes(failing string) func(context.Context, pgx.Tx) (bool, error) {
	return func(ctx context.Context, tx pgx.Tx) (bool, error) {
		var failed bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ops_item WHERE id = $1 AND `+failing+`)`, s.id).Scan(&failed)
		return !failed, err
	}
}

func update(t *testing.T, pool *pgxpool.Pool, spec renameSpec) (item, bool, error) {
	t.Helper()
	var (
		v     item
		found bool
	)
	err := inTx(t, pool, func(tx pgx.Tx) error {
		u, err := row.Update[item](t.Context(), tx, spec)
		v, found = u.Value, u.Change == row.Changed
		return err
	})
	return v, found, err
}

func addItem(t *testing.T, pool *pgxpool.Pool, name, state string) uuid.UUID {
	t.Helper()
	return queryOne[uuid.UUID](t, pool, `INSERT INTO ops_item (name, state) VALUES ($1, $2) RETURNING id`, name, state)
}

func TestUpdateReevaluatesGuardsWhenNoRowChanged(t *testing.T) {
	errState, errName := errors.New("state"), errors.New("name")
	tests := []struct {
		name      string
		itemName  string
		state     string
		missing   bool
		wantErr   error
		wantFound bool
	}{
		{name: "updated", itemName: "old", state: "ready", wantFound: true},
		{name: "second guard refuses", itemName: "locked", state: "ready", wantErr: errName},
		{name: "first guard refuses", itemName: "old", state: "closed", wantErr: errState},
		{name: "both refuse, the first answers", itemName: "locked", state: "closed", wantErr: errState},
		{name: "no row", missing: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool := newPool(t)
			id := uuid.Must(uuid.NewV7())
			if !tt.missing {
				id = addItem(t, pool, tt.itemName, tt.state)
			}
			spec := renameSpec{id: id, name: "new", errState: errState, errName: errName}

			v, found, err := update(t, pool, spec)

			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if found != tt.wantFound {
				t.Errorf("found = %v, want %v", found, tt.wantFound)
			}
			if found && v.Name != "new" {
				t.Errorf("name = %q, want new", v.Name)
			}
		})
	}
}

// purgeRequest is the PurgeRequester of ops_item: it writes the state and guards on it.
type purgeRequest struct {
	id       uuid.UUID
	errState error
}

func (s purgeRequest) Update(ctx context.Context, tx pgx.Tx) (row.Updated[item], error) {
	var v item
	err := tx.QueryRow(ctx,
		`UPDATE ops_item SET state = 'purge_requested' WHERE id = $1 AND state = 'deleted' RETURNING id, name`,
		s.id).Scan(&v.ID, &v.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return row.Updated[item]{}, nil
	}
	if err != nil {
		return row.Updated[item]{}, err
	}
	return row.Updated[item]{Value: v, Change: row.Changed}, nil
}

func (s purgeRequest) Guards() []row.Guard {
	passes := func(ctx context.Context, tx pgx.Tx) (bool, error) {
		var failed bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ops_item WHERE id = $1 AND state <> 'deleted')`, s.id).Scan(&failed)
		return !failed, err
	}
	return []row.Guard{check{fn: passes, err: s.errState}}
}

func TestRequestPurgeWritesStateOrAnswersGuard(t *testing.T) {
	pool := newPool(t)
	errState := errors.New("not deleted")
	deleted, ready := addItem(t, pool, "d", "deleted"), addItem(t, pool, "r", "ready")

	run := func(id uuid.UUID) (bool, error) {
		var found bool
		err := inTx(t, pool, func(tx pgx.Tx) error {
			u, err := row.RequestPurge[item](t.Context(), tx, purgeRequest{id: id, errState: errState})
			found = u.Change == row.Changed
			return err
		})
		return found, err
	}

	if found, err := run(deleted); err != nil || !found {
		t.Fatalf("deleted: found=%v err=%v", found, err)
	}
	if got := queryOne[string](t, pool, `SELECT state FROM ops_item WHERE id = $1`, deleted); got != "purge_requested" {
		t.Errorf("state = %q, want purge_requested", got)
	}
	if found, err := run(ready); !errors.Is(err, errState) || found {
		t.Errorf("ready: found=%v err=%v, want the guard error", found, err)
	}
	if found, err := run(uuid.Must(uuid.NewV7())); err != nil || found {
		t.Errorf("missing: found=%v err=%v, want not found", found, err)
	}
}

// itemPurger is the Purger of a row of ops_item. A row in state busy is refused by a
// guard and a row with a child is refused by a conflict.
type itemPurger struct {
	log                *calls
	id                 uuid.UUID
	errBusy, errParent error
}

func (s itemPurger) Purge(ctx context.Context, tx pgx.Tx) (bool, error) {
	s.log.add("purge")
	tag, err := tx.Exec(ctx, `DELETE FROM ops_item WHERE id = $1 AND state <> 'busy'`, s.id)
	return tag.RowsAffected() == 1, err
}

func (s itemPurger) Target() entity.RuntimeID {
	return entity.RuntimeID{Type: itemType, UUID: s.id}
}

func (s itemPurger) Guards() []row.Guard {
	passes := func(ctx context.Context, tx pgx.Tx) (bool, error) {
		var busy bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ops_item WHERE id = $1 AND state = 'busy')`, s.id).Scan(&busy)
		return !busy, err
	}
	return []row.Guard{check{fn: passes, err: s.errBusy}}
}

func (s itemPurger) Conflicts() []row.Conflict {
	exists := func(ctx context.Context, tx pgx.Tx) (bool, error) {
		s.log.add("conflict")
		var has bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ops_child WHERE item_id = $1)`, s.id).Scan(&has)
		return has, err
	}
	return []row.Conflict{check{fn: exists, err: s.errParent}}
}

// createItem makes an item with a preset role and an owning scope through the ops.
func createItem(t *testing.T, pool *pgxpool.Pool, scope entity.RuntimeID, state string) item {
	t.Helper()
	v, err := dbtest.InTxValue(t, pool, func(tx pgx.Tx) (item, error) {
		return row.CreateWithRoles(t.Context(), graph.New(), tx, itemCreator{log: &calls{}, name: "n", scopes: []entity.RuntimeID{scope}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE ops_item SET state = $2 WHERE id = $1`, v.ID, state); err != nil {
		t.Fatal(err)
	}
	return v
}

func purge(t *testing.T, pool *pgxpool.Pool, spec itemPurger) (bool, error) {
	t.Helper()
	var ok bool
	err := inTx(t, pool, func(tx pgx.Tx) error {
		var err error
		ok, err = row.Purge(t.Context(), graph.New(), tx, spec)
		return err
	})
	return ok, err
}

func TestPurgeChecksConflictsBeforeDelete(t *testing.T) {
	pool := newPool(t)
	scope := scopeID()
	provision(t, pool, scope)
	v := createItem(t, pool, scope, "ready")
	if _, err := pool.Exec(t.Context(), `INSERT INTO ops_child (item_id) VALUES ($1)`, v.ID); err != nil {
		t.Fatal(err)
	}
	errParent := errors.New("has a child")
	log := &calls{}

	ok, err := purge(t, pool, itemPurger{log: log, id: v.ID, errParent: errParent})

	if !errors.Is(err, errParent) || ok {
		t.Fatalf("ok=%v err=%v, want the conflict error", ok, err)
	}
	log.want(t, "conflict")
	wantCounts(t, pool, map[string]int{"ops_item": 1, "virtual_entities": 2})
}

func TestPurgeDeletesRowAndTearsDownGraph(t *testing.T) {
	pool := newPool(t)
	scope, other := scopeID(), scopeID()
	provision(t, pool, scope, other)
	addPreset(t, pool)
	v := createItem(t, pool, scope, "ready")
	if got := countOf(t, pool, "roles"); got != 1 {
		t.Fatalf("roles = %d, want the preset role", got)
	}
	log := &calls{}

	ok, err := purge(t, pool, itemPurger{log: log, id: v.ID})

	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	log.want(t, "conflict", "purge")
	// Left: the two scope nodes with their self rows.
	wantCounts(t, pool, map[string]int{
		"ops_item": 0, "roles": 0, "virtual_entities": 2, "entity_memberships": 2, "scope_bindings": 2,
	})
}

func TestPurgeAnswersFailingGuardAndLeavesGraph(t *testing.T) {
	pool := newPool(t)
	scope := scopeID()
	provision(t, pool, scope)
	v := createItem(t, pool, scope, "busy")
	errBusy := errors.New("busy")

	ok, err := purge(t, pool, itemPurger{log: &calls{}, id: v.ID, errBusy: errBusy})

	if !errors.Is(err, errBusy) || ok {
		t.Fatalf("ok=%v err=%v, want the guard error", ok, err)
	}
	wantCounts(t, pool, map[string]int{"ops_item": 1, "virtual_entities": 2})
}

func TestPurgeMissingRowIsNotDeleted(t *testing.T) {
	pool := newPool(t)

	ok, err := purge(t, pool, itemPurger{log: &calls{}, id: uuid.Must(uuid.NewV7())})

	if err != nil || ok {
		t.Fatalf("ok=%v err=%v, want false and no error", ok, err)
	}
}

type fieldSpec struct {
	log *calls
	pre []row.Precondition
}

func (s fieldSpec) InsertField(ctx context.Context, tx pgx.Tx, owner entity.RuntimeID) (uuid.UUID, error) {
	s.log.add("insert")
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO ops_item (name) VALUES ($1) RETURNING id`, owner.UUID.String()).Scan(&id)
	return id, err
}

func (s fieldSpec) InsertDangling(ctx context.Context, tx pgx.Tx) (uuid.UUID, error) {
	s.log.add("insert")
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO ops_item (name) VALUES ('dangling') RETURNING id`).Scan(&id)
	return id, err
}

func (s fieldSpec) Preconditions() []row.Precondition { return s.pre }

func TestCreateFieldAndDanglingWriteNoGraph(t *testing.T) {
	pool := newPool(t)
	owner := newItemID()
	log := &calls{}
	spec := fieldSpec{log: log, pre: []row.Precondition{log.precondition("p1", false, nil)}}

	mustTx(t, pool, func(tx pgx.Tx) error {
		if _, err := row.CreateField[uuid.UUID](t.Context(), tx, owner, spec); err != nil {
			return err
		}
		_, err := row.CreateDangling[uuid.UUID](t.Context(), tx, spec)
		return err
	})

	log.want(t, "p1", "insert", "p1", "insert")
	wantCounts(t, pool, map[string]int{"ops_item": 2, "virtual_entities": 0, "entity_memberships": 0, "scope_bindings": 0})
}

func TestCreateFieldAndDanglingRefusedByPrecondition(t *testing.T) {
	pool := newPool(t)
	errPre := errors.New("refused")
	log := &calls{}
	spec := fieldSpec{log: log, pre: []row.Precondition{log.precondition("p1", true, errPre)}}

	err := inTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.CreateField[uuid.UUID](t.Context(), tx, newItemID(), spec)
		return err
	})
	if !errors.Is(err, errPre) {
		t.Errorf("field: got %v, want the precondition error", err)
	}
	err = inTx(t, pool, func(tx pgx.Tx) error {
		_, err := row.CreateDangling[uuid.UUID](t.Context(), tx, spec)
		return err
	})
	if !errors.Is(err, errPre) {
		t.Errorf("dangling: got %v, want the precondition error", err)
	}
	log.want(t, "p1", "p1")
	wantCounts(t, pool, map[string]int{"ops_item": 0})
}

// linkSpec is the RelationCreator and RelationPurger of a row of ops_link.
type linkSpec struct {
	log     *calls
	pair    row.Pair
	pre     []row.Precondition
	errBusy error
	busy    bool
}

func (s linkSpec) InsertRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	s.log.add("insert")
	tag, err := tx.Exec(ctx,
		`INSERT INTO ops_link (scope_id, target_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, s.pair.Scope.UUID, s.pair.Target.UUID)
	return tag.RowsAffected() == 1, err
}

func (s linkSpec) PurgeRelation(ctx context.Context, tx pgx.Tx) (bool, error) {
	s.log.add("purge")
	tag, err := tx.Exec(ctx, `DELETE FROM ops_link WHERE scope_id = $1 AND target_id = $2`, s.pair.Scope.UUID, s.pair.Target.UUID)
	return tag.RowsAffected() == 1, err
}

func (s linkSpec) Pair() row.Pair                    { return s.pair }
func (s linkSpec) Preconditions() []row.Precondition { return s.pre }

func (s linkSpec) Conflicts() []row.Conflict {
	exists := func(context.Context, pgx.Tx) (bool, error) {
		s.log.add("conflict")
		return s.busy, nil
	}
	return []row.Conflict{check{fn: exists, err: s.errBusy}}
}

func newLink(t *testing.T, pool *pgxpool.Pool) (project, group entity.RuntimeID) {
	t.Helper()
	project = entity.RuntimeID{Type: "project", UUID: uuid.Must(uuid.NewV7())}
	group = entity.RuntimeID{Type: "resource_group", UUID: uuid.Must(uuid.NewV7())}
	provision(t, pool, project, group)
	return project, group
}

func createLink(t *testing.T, pool *pgxpool.Pool, spec linkSpec) (bool, error) {
	t.Helper()
	var inserted bool
	err := inTx(t, pool, func(tx pgx.Tx) error {
		var err error
		inserted, err = row.CreateRelation(t.Context(), graph.New(), tx, spec)
		return err
	})
	return inserted, err
}

func purgeLink(t *testing.T, pool *pgxpool.Pool, spec linkSpec) (bool, error) {
	t.Helper()
	var ok bool
	err := inTx(t, pool, func(tx pgx.Tx) error {
		var err error
		ok, err = row.PurgeRelation(t.Context(), graph.New(), tx, spec)
		return err
	})
	return ok, err
}

func TestCreateRelationGovernsTargetAndSharesScopeUnderRead(t *testing.T) {
	pool := newPool(t)
	project, group := newLink(t, pool)
	log := &calls{}
	spec := linkSpec{log: log, pair: row.Pair{Scope: project, Target: group}, pre: []row.Precondition{log.precondition("p1", false, nil)}}

	inserted, err := createLink(t, pool, spec)

	if err != nil || !inserted {
		t.Fatalf("inserted=%v err=%v", inserted, err)
	}
	log.want(t, "p1", "insert")
	p, g := nodeOf(t, pool, project), nodeOf(t, pool, group)
	// The scope governs the target under READ.
	if c, ok := bound(t, pool, g, p); !ok || c == nil || *c != 1 {
		t.Errorf("scope govern: found=%v cap=%v, want READ", ok, c)
	}
	// The target holds a share of the scope with READ on every field.
	if capped, ok := edge(t, pool, g, p); !ok || !capped {
		t.Errorf("share: found=%v capped=%v, want a capped share", ok, capped)
	}
	if got := queryOne[int](t, pool,
		`SELECT count(*) FROM entity_membership_caps c JOIN entity_memberships m ON m.id = c.membership_id
		 WHERE m.virtual_entity_id = $1 AND m.member_entity_id = $2 AND c.permission = 1 AND c.all_fields`, g, p); got != 1 {
		t.Errorf("READ cap rows = %d, want 1", got)
	}
	wantCounts(t, pool, map[string]int{"entity_memberships": 3, "scope_bindings": 3, "entity_membership_caps": 1})
}

func TestCreateRelationAgainWritesNothingNew(t *testing.T) {
	pool := newPool(t)
	project, group := newLink(t, pool)
	spec := linkSpec{log: &calls{}, pair: row.Pair{Scope: project, Target: group}}
	if _, err := createLink(t, pool, spec); err != nil {
		t.Fatal(err)
	}

	inserted, err := createLink(t, pool, spec)

	if err != nil || inserted {
		t.Fatalf("inserted=%v err=%v, want false and no error", inserted, err)
	}
	wantCounts(t, pool, map[string]int{"ops_link": 1, "entity_memberships": 3, "scope_bindings": 3, "entity_membership_caps": 1})
}

func TestCreateRelationRefusedByPreconditionAndMissingNode(t *testing.T) {
	pool := newPool(t)
	project, group := newLink(t, pool)
	errPre := errors.New("refused")
	log := &calls{}

	_, err := createLink(t, pool, linkSpec{log: log, pair: row.Pair{Scope: project, Target: group},
		pre: []row.Precondition{log.precondition("p1", true, errPre)}})
	if !errors.Is(err, errPre) {
		t.Errorf("got %v, want the precondition error", err)
	}
	log.want(t, "p1")
	wantCounts(t, pool, map[string]int{"ops_link": 0})

	missing := entity.RuntimeID{Type: "resource_group", UUID: uuid.Must(uuid.NewV7())}
	_, err = createLink(t, pool, linkSpec{log: &calls{}, pair: row.Pair{Scope: project, Target: missing}})
	if !errors.Is(err, errcode.NotFound) {
		t.Errorf("got %v, want NotFound for a target without a node", err)
	}
	wantCounts(t, pool, map[string]int{"ops_link": 0})
}

func TestPurgeRelationRemovesGovernAndEmptyShare(t *testing.T) {
	pool := newPool(t)
	project, group := newLink(t, pool)
	pair := row.Pair{Scope: project, Target: group}
	if _, err := createLink(t, pool, linkSpec{log: &calls{}, pair: pair}); err != nil {
		t.Fatal(err)
	}
	log := &calls{}

	ok, err := purgeLink(t, pool, linkSpec{log: log, pair: pair})

	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	log.want(t, "conflict", "purge")
	// Left: the self own and self govern of the two nodes.
	wantCounts(t, pool, map[string]int{"ops_link": 0, "entity_memberships": 2, "scope_bindings": 2, "entity_membership_caps": 0})
}

func TestPurgeRelationKeepsShareWithOtherBits(t *testing.T) {
	pool := newPool(t)
	project, group := newLink(t, pool)
	pair := row.Pair{Scope: project, Target: group}
	if _, err := createLink(t, pool, linkSpec{log: &calls{}, pair: pair}); err != nil {
		t.Fatal(err)
	}
	p, g := nodeOf(t, pool, project), nodeOf(t, pool, group)
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO entity_membership_caps (membership_id, permission)
		 SELECT id, 2 FROM entity_memberships WHERE virtual_entity_id = $1 AND member_entity_id = $2`, g, p); err != nil {
		t.Fatal(err)
	}

	if _, err := purgeLink(t, pool, linkSpec{log: &calls{}, pair: pair}); err != nil {
		t.Fatal(err)
	}

	if capped, ok := edge(t, pool, g, p); !ok || !capped {
		t.Errorf("share: found=%v capped=%v, want the share to stay", ok, capped)
	}
	if got := queryOne[int](t, pool, `SELECT permission FROM entity_membership_caps`); got != 2 {
		t.Errorf("remaining cap = %d, want UPDATE only", got)
	}
	if _, ok := bound(t, pool, g, p); ok {
		t.Error("the scope still governs the target")
	}
}

func TestPurgeRelationConflictAndMissingRow(t *testing.T) {
	pool := newPool(t)
	project, group := newLink(t, pool)
	pair := row.Pair{Scope: project, Target: group}
	errBusy := errors.New("busy")

	if _, err := createLink(t, pool, linkSpec{log: &calls{}, pair: pair}); err != nil {
		t.Fatal(err)
	}
	ok, err := purgeLink(t, pool, linkSpec{log: &calls{}, pair: pair, busy: true, errBusy: errBusy})
	if !errors.Is(err, errBusy) || ok {
		t.Errorf("conflict: ok=%v err=%v", ok, err)
	}
	wantCounts(t, pool, map[string]int{"ops_link": 1, "entity_membership_caps": 1})

	if _, err := purgeLink(t, pool, linkSpec{log: &calls{}, pair: pair}); err != nil {
		t.Fatal(err)
	}
	ok, err = purgeLink(t, pool, linkSpec{log: &calls{}, pair: pair})
	if err != nil || ok {
		t.Errorf("missing row: ok=%v err=%v, want false and no error", ok, err)
	}
}

// TestFamiliesDoNotMix checks that no spec interface of one family is satisfied by
// another, which is what makes a spec of one family fail to compile in the function of
// another. Updater and PurgeRequester share a method set by design.
func TestFamiliesDoNotMix(t *testing.T) {
	families := map[string]reflect.Type{
		"EntityCreator":        reflect.TypeFor[row.EntityCreator[item]](),
		"FieldCreator":         reflect.TypeFor[row.FieldCreator[item]](),
		"DanglingFieldCreator": reflect.TypeFor[row.DanglingFieldCreator[item]](),
		"RelationCreator":      reflect.TypeFor[row.RelationCreator](),
		"Updater":              reflect.TypeFor[row.Updater[item]](),
		"Purger":               reflect.TypeFor[row.Purger](),
		"RelationPurger":       reflect.TypeFor[row.RelationPurger](),
	}
	for from, a := range families {
		for to, b := range families {
			if from != to && a.Implements(b) {
				t.Errorf("a %s is also a %s", from, to)
			}
		}
	}
}

// unchangedSpec is an Updater whose row already holds the asked value.
type unchangedSpec struct{ log *calls }

func (s unchangedSpec) Update(context.Context, pgx.Tx) (row.Updated[item], error) {
	return row.Updated[item]{Value: item{Name: "same"}, Change: row.Unchanged}, nil
}

func (s unchangedSpec) Guards() []row.Guard {
	return []row.Guard{s.log.guard("g1")}
}

func TestUpdateReturnsUnchangedWithoutTheGuards(t *testing.T) {
	pool := newPool(t)
	log := &calls{}
	var u row.Updated[item]
	err := inTx(t, pool, func(tx pgx.Tx) error {
		var err error
		u, err = row.Update[item](t.Context(), tx, unchangedSpec{log: log})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if u.Change != row.Unchanged || u.Value.Name != "same" {
		t.Errorf("got %+v, want the row as it is, Unchanged", u)
	}
	log.want(t)
}

package rbacstore_test

import (
	"fmt"
	"maps"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
)

const (
	read   = rbac.PermissionRead
	update = rbac.PermissionUpdate
	create = rbac.PermissionCreate
)

const (
	typeFolder  entity.Type = "vfolder"
	typeProject entity.Type = "project"
	typeDomain  entity.Type = "domain"
)

// graphFixture writes the permission graph rows of one case. The expected bits follow
// owned_permissions and governed_permissions of
// ai.backend.manager.repositories.ops.v2.permission.read.PermissionReadOps on origin/main.
type graphFixture struct {
	t    *testing.T
	pool *pgxpool.Pool
	user entity.UserID
	seq  int
}

func newFixture(t *testing.T, pool *pgxpool.Pool) *graphFixture {
	t.Helper()
	return &graphFixture{t: t, pool: pool, user: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))}
}

func (f *graphFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func (f *graphFixture) one(sql string, args ...any) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if err := f.pool.QueryRow(f.t.Context(), sql, args...).Scan(&id); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// node adds an entity with its node, which owns and governs itself.
func (f *graphFixture) node(t entity.Type) (entity.RuntimeID, uuid.UUID) {
	f.t.Helper()
	id := entity.RuntimeID{Type: t, UUID: uuid.Must(uuid.NewV7())}
	n := f.one(`INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`, string(t), id.UUID)
	f.own(n, n, false)
	f.govern(n, n, nil)
	return id, n
}

// bare adds an entity that has no node.
func (f *graphFixture) bare(t entity.Type) entity.RuntimeID {
	return entity.RuntimeID{Type: t, UUID: uuid.Must(uuid.NewV7())}
}

func (f *graphFixture) own(scopeNode, memberNode uuid.UUID, capped bool) uuid.UUID {
	f.t.Helper()
	return f.one(`INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, $3)
		ON CONFLICT (virtual_entity_id, member_entity_id) DO UPDATE SET capped = EXCLUDED.capped RETURNING id`,
		scopeNode, memberNode, capped)
}

func (f *graphFixture) govern(node, scopeNode uuid.UUID, capBits *rbac.Permission) {
	f.t.Helper()
	var c *int16
	if capBits != nil {
		v := int16(*capBits)
		c = &v
	}
	f.exec(`INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $2, $3)
		ON CONFLICT (virtual_entity_id, scope_entity_id) DO UPDATE SET permission_cap = EXCLUDED.permission_cap`,
		node, scopeNode, c)
}

// share turns the own edge into a capped one with a cap row per bit.
func (f *graphFixture) share(scopeNode, memberNode uuid.UUID, allFields bool, bits ...rbac.Permission) {
	f.t.Helper()
	m := f.own(scopeNode, memberNode, true)
	for _, b := range bits {
		f.exec(`INSERT INTO entity_membership_caps (membership_id, permission, all_fields) VALUES ($1, $2, $3)`, m, int16(b), allFields)
	}
}

// grant gives the user a role of the scope that holds the bits on the subject type, one
// permission row per bit.
func (f *graphFixture) grant(scope entity.RuntimeID, status string, subject entity.Type, bits ...rbac.Permission) {
	f.t.Helper()
	f.insertRole(roleSpec{scope: scope, status: status, subject: subject, allFields: true}, bits)
}

// grantField is grant with permission rows on a field path.
func (f *graphFixture) grantField(scope entity.RuntimeID, subject entity.Type, bits ...rbac.Permission) {
	f.t.Helper()
	f.insertRole(roleSpec{scope: scope, status: "ready", subject: subject}, bits)
}

type roleSpec struct {
	scope     entity.RuntimeID
	status    string
	subject   entity.Type
	allFields bool
}

func (f *graphFixture) insertRole(spec roleSpec, bits []rbac.Permission) {
	f.t.Helper()
	f.seq++
	role := f.one(`INSERT INTO roles (name, source, state, deleted_at, scope_type, scope_id)
		VALUES ($1, 'custom', $2::varchar, CASE WHEN $2::varchar = 'ready' THEN NULL ELSE now() END, $3, $4) RETURNING id`,
		fmt.Sprintf("role-%s-%d", f.user.UUID(), f.seq), spec.status, string(spec.scope.Type), spec.scope.UUID)
	for _, b := range bits {
		f.exec(`INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, $4)`,
			role, string(spec.subject), int16(b), spec.allFields)
	}
	f.exec(`INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, f.user.UUID(), role)
}

func (f *graphFixture) actorUser(role rbac.SystemRole) requestctx.ActorUser {
	if role == rbac.RoleUnknown {
		role = rbac.User
	}
	return requestctx.ActorUser{ID: f.user, Role: role}
}

// governorNode returns the node of an entity added with node.
func governorNode(f *graphFixture, id entity.RuntimeID) uuid.UUID {
	f.t.Helper()
	return f.one(`SELECT id FROM virtual_entities WHERE entity_type = $1 AND entity_id = $2`, string(id.Type), id.UUID)
}

func capOf(p rbac.Permission) *rbac.Permission { return &p }

func newReaderPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	// The users table is outside the graph; the rows of role_user_relations name a user id only.
	if _, err := pool.Exec(t.Context(), `ALTER TABLE role_user_relations DROP CONSTRAINT fk_role_user_relations_user_id_users`); err != nil {
		t.Fatal(err)
	}
	return pool
}

type bits = map[entity.RuntimeID]rbac.Permission

func TestReaderOwned(t *testing.T) {
	var _ rbacstore.PermissionReader = rbacstore.NewReader()
	pool := newReaderPool(t)
	cases := []struct {
		name  string
		role  rbac.SystemRole
		build func(f *graphFixture) ([]entity.RuntimeID, bits)
	}{
		{
			name: "role of the scope that owns and governs the entity",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(sn, en, false)
				f.govern(en, sn, nil)
				f.grant(scope, "ready", typeFolder, read, update)
				return []entity.RuntimeID{e}, bits{e: read | update}
			},
		},
		{
			name: "the entity governs itself, so a role of its own scope applies",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				e, _ := f.node(typeFolder)
				f.grant(e, "ready", typeFolder, read)
				return []entity.RuntimeID{e}, bits{e: read}
			},
		},
		{
			name: "govern cap of the owning node clips the role of its governor",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				governor, _ := f.node(typeDomain)
				_, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(sn, en, false)
				f.govern(sn, governorNode(f, governor), capOf(read|create))
				f.grant(governor, "ready", typeFolder, read, update, create)
				return []entity.RuntimeID{e}, bits{e: read | create}
			},
		},
		{
			name: "paths of two governors are OR-ed after each is clipped",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				a, _ := f.node(typeProject)
				b, _ := f.node(typeDomain)
				_, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(sn, en, false)
				f.govern(sn, governorNode(f, a), capOf(read))
				f.govern(sn, governorNode(f, b), capOf(update))
				f.grant(a, "ready", typeFolder, read, update)
				f.grant(b, "ready", typeFolder, read, update, create)
				return []entity.RuntimeID{e}, bits{e: read | update}
			},
		},
		{
			name: "share cap with a cap row on every field limits the bits",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.share(sn, en, true, read)
				f.grant(scope, "ready", typeFolder, read, update)
				return []entity.RuntimeID{e}, bits{e: read}
			},
		},
		{
			name: "share cap on a field path does not answer",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.share(sn, en, false, read)
				f.grant(scope, "ready", typeFolder, read)
				return []entity.RuntimeID{e}, nil
			},
		},
		{
			name: "share answers only through the govern edge of its own node",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				parent, pn := f.node(typeDomain)
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(pn, sn, false)
				f.govern(sn, pn, nil)
				f.share(sn, en, true, read)
				f.grant(parent, "ready", typeFolder, read)
				f.grant(scope, "ready", typeFolder, update)
				return []entity.RuntimeID{e}, nil
			},
		},
		{
			name: "share under a cap of no bit",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.share(sn, en, true)
				f.grant(scope, "ready", typeFolder, read)
				return []entity.RuntimeID{e}, nil
			},
		},
		{
			name: "scope binding cap of no bit",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(sn, en, false)
				f.govern(sn, sn, capOf(0))
				f.grant(scope, "ready", typeFolder, read)
				return []entity.RuntimeID{e}, nil
			},
		},
		{
			name: "share cap row of another bit leaves the bit out",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.share(sn, en, true, update)
				f.grant(scope, "ready", typeFolder, read)
				return []entity.RuntimeID{e}, nil
			},
		},
		{
			name: "scope binding cap and share cap both apply",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.share(sn, en, true, read, update)
				f.govern(sn, sn, capOf(update|create))
				f.grant(scope, "ready", typeFolder, read, update, create)
				return []entity.RuntimeID{e}, bits{e: update}
			},
		},
		{
			name: "no role grants the entity type",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(sn, en, false)
				f.grant(scope, "ready", typeProject, read)
				return []entity.RuntimeID{e}, nil
			},
		},
		{
			name: "permission rows on a field path wait for the field check",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(sn, en, false)
				f.grantField(scope, typeFolder, read)
				return []entity.RuntimeID{e}, nil
			},
		},
		{
			name: "deleted role",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(sn, en, false)
				f.grant(scope, "deleted", typeFolder, read)
				return []entity.RuntimeID{e}, nil
			},
		},
		{
			name: "user role row removed",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(sn, en, false)
				f.grant(scope, "ready", typeFolder, read)
				f.exec(`DELETE FROM role_user_relations WHERE user_id = $1`, f.user.UUID())
				return []entity.RuntimeID{e}, nil
			},
		},
		{
			name: "entity without a node",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				return []entity.RuntimeID{f.bare(typeFolder)}, nil
			},
		},
		{
			name: "entities of two types resolve in one call",
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				scope, sn := f.node(typeDomain)
				folder, fn := f.node(typeFolder)
				project, pn := f.node(typeProject)
				f.own(sn, fn, false)
				f.own(sn, pn, false)
				f.govern(fn, sn, nil)
				f.govern(pn, sn, nil)
				f.grant(scope, "ready", typeFolder, read)
				f.grant(scope, "ready", typeProject, update)
				return []entity.RuntimeID{folder, project}, bits{folder: read, project: update}
			},
		},
		{
			name: "superadmin holds every bit on an entity that has a node",
			role: rbac.Superadmin,
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				e, _ := f.node(typeFolder)
				return []entity.RuntimeID{e}, bits{e: rbac.PermissionFull()}
			},
		},
		{
			name: "superadmin holds nothing on an entity without a node",
			role: rbac.Superadmin,
			build: func(f *graphFixture) ([]entity.RuntimeID, bits) {
				return []entity.RuntimeID{f.bare(typeFolder)}, nil
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, pool)
			ids, want := c.build(f)
			p := f.actorUser(c.role)
			got := readWith(t, pool, func(tx pgx.Tx) (bits, error) {
				return rbacstore.NewReader().Owned(t.Context(), tx, p, ids)
			})
			assertBits(t, got, want)
			assertReadable(t, pool, readableCase{user: p, ids: ids, owned: got})
		})
	}
}

// readableCase is a user, the ids it was asked about and the bits Owned answered.
type readableCase struct {
	user  requestctx.ActorUser
	ids   []entity.RuntimeID
	owned bits
}

// assertReadable requires ReadableSQL to hold on exactly the ids Owned gives the READ of. It does
// not decide a superadmin, who has no condition, nor a deployment (ReadableSQL).
func assertReadable(t *testing.T, pool *pgxpool.Pool, c readableCase) {
	t.Helper()
	p, ids, owned := c.user, c.ids, c.owned
	if p.Role == rbac.Superadmin {
		return
	}
	stmt := "SELECT " + rbacstore.ReadableSQL(rbacstore.ReadableRefs{ID: "$1::uuid", Type: "$2", User: "$3", Bit: "$4::smallint"})
	for _, id := range ids {
		if id.Type == "deployment" {
			continue
		}
		var readable bool
		if err := pool.QueryRow(t.Context(), stmt, id.UUID, string(id.Type), p.ID.UUID(), int16(read)).Scan(&readable); err != nil {
			t.Fatal(err)
		}
		if want := owned[id].Covers(read); readable != want {
			t.Errorf("ReadableSQL of %v = %v, want %v as Owned decides", id, readable, want)
		}
	}
}

func TestReaderGoverned(t *testing.T) {
	pool := newReaderPool(t)
	cases := []struct {
		name  string
		role  rbac.SystemRole
		build func(f *graphFixture) (rbacstore.ScopeQuery, bits)
	}{
		{
			name: "role of the scope itself",
			build: func(f *graphFixture) (rbacstore.ScopeQuery, bits) {
				scope, _ := f.node(typeProject)
				f.grant(scope, "ready", typeFolder, read, create)
				return rbacstore.ScopeQuery{Type: typeFolder, Scopes: []entity.RuntimeID{scope}}, bits{scope: read | create}
			},
		},
		{
			name: "role of the scope that governs the scope",
			build: func(f *graphFixture) (rbacstore.ScopeQuery, bits) {
				parent, pn := f.node(typeDomain)
				scope, sn := f.node(typeProject)
				f.own(pn, sn, false)
				f.govern(sn, pn, nil)
				f.grant(parent, "ready", typeFolder, create)
				return rbacstore.ScopeQuery{Type: typeFolder, Scopes: []entity.RuntimeID{scope}}, bits{scope: create}
			},
		},
		{
			name: "scope binding cap clips the role of a governor that does not own the scope",
			build: func(f *graphFixture) (rbacstore.ScopeQuery, bits) {
				parent, _ := f.node(typeDomain)
				scope, sn := f.node(typeProject)
				f.govern(sn, governorNode(f, parent), capOf(read))
				f.grant(parent, "ready", typeFolder, read, create)
				return rbacstore.ScopeQuery{Type: typeFolder, Scopes: []entity.RuntimeID{scope}}, bits{scope: read}
			},
		},
		{
			name: "share cap answers only for the type of the scope itself",
			build: func(f *graphFixture) (rbacstore.ScopeQuery, bits) {
				parent, pn := f.node(typeDomain)
				scope, sn := f.node(typeProject)
				f.share(pn, sn, true, read)
				f.grant(parent, "ready", typeFolder, read)
				return rbacstore.ScopeQuery{Type: typeFolder, Scopes: []entity.RuntimeID{scope}}, nil
			},
		},
		{
			name: "share cap on the scope type answers through the node of the sharer",
			build: func(f *graphFixture) (rbacstore.ScopeQuery, bits) {
				parent, pn := f.node(typeDomain)
				scope, sn := f.node(typeProject)
				f.share(pn, sn, true, read)
				f.grant(parent, "ready", typeProject, read, update)
				return rbacstore.ScopeQuery{Type: typeProject, Scopes: []entity.RuntimeID{scope}}, bits{scope: read}
			},
		},
		{
			name: "two scopes, one granted",
			build: func(f *graphFixture) (rbacstore.ScopeQuery, bits) {
				granted, _ := f.node(typeProject)
				other, _ := f.node(typeProject)
				f.grant(granted, "ready", typeFolder, create)
				return rbacstore.ScopeQuery{Type: typeFolder, Scopes: []entity.RuntimeID{granted, other}}, bits{granted: create}
			},
		},
		{
			name: "deleted role",
			build: func(f *graphFixture) (rbacstore.ScopeQuery, bits) {
				scope, _ := f.node(typeProject)
				f.grant(scope, "deleted", typeFolder, create)
				return rbacstore.ScopeQuery{Type: typeFolder, Scopes: []entity.RuntimeID{scope}}, nil
			},
		},
		{
			name: "role of another entity type",
			build: func(f *graphFixture) (rbacstore.ScopeQuery, bits) {
				scope, _ := f.node(typeProject)
				f.grant(scope, "ready", typeProject, create)
				return rbacstore.ScopeQuery{Type: typeFolder, Scopes: []entity.RuntimeID{scope}}, nil
			},
		},
		{
			name: "scope without a node",
			build: func(f *graphFixture) (rbacstore.ScopeQuery, bits) {
				return rbacstore.ScopeQuery{Type: typeFolder, Scopes: []entity.RuntimeID{f.bare(typeProject)}}, nil
			},
		},
		{
			name: "superadmin holds every bit within a scope that has a node",
			role: rbac.Superadmin,
			build: func(f *graphFixture) (rbacstore.ScopeQuery, bits) {
				scope, _ := f.node(typeProject)
				bare := f.bare(typeProject)
				return rbacstore.ScopeQuery{Type: typeFolder, Scopes: []entity.RuntimeID{scope, bare}}, bits{scope: rbac.PermissionFull()}
			},
		},
		{
			name: "no scopes",
			build: func(f *graphFixture) (rbacstore.ScopeQuery, bits) {
				return rbacstore.ScopeQuery{Type: typeFolder}, nil
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, pool)
			q, want := c.build(f)
			p := f.actorUser(c.role)
			got := readWith(t, pool, func(tx pgx.Tx) (bits, error) {
				return rbacstore.NewReader().Governed(t.Context(), tx, p, q)
			})
			assertBits(t, got, want)
		})
	}
}

func readWith(t *testing.T, pool *pgxpool.Pool, fn func(tx pgx.Tx) (bits, error)) bits {
	t.Helper()
	var got bits
	err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		var err error
		got, err = fn(tx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func assertBits(t *testing.T, got, want bits) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

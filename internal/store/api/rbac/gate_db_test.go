package rbacstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
)

// call runs one Gate method inside the transaction tx.
type call func(g *rbacstore.Gate, ctx context.Context, tx pgx.Tx) error

func opOf(perm rbac.Permission) rbac.Operation {
	return rbac.Operation{EntityType: typeFolder, Permission: perm, CodeOperation: errcode.Update}
}

func single(id entity.RuntimeID, perm rbac.Permission) call {
	return func(g *rbacstore.Gate, ctx context.Context, tx pgx.Tx) error {
		return g.Single(ctx, tx, rbac.SingleOp{Operation: opOf(perm)}, id)
	}
}

func relation(from, to entity.RuntimeID, perm rbac.Permission) call {
	return func(g *rbacstore.Gate, ctx context.Context, tx pgx.Tx) error {
		return g.Relation(ctx, tx, rbac.RelationOp{Operation: opOf(perm)}, []entity.RuntimeID{from, to})
	}
}

func scope(perm rbac.Permission, scopes ...entity.RuntimeID) call {
	return func(g *rbacstore.Gate, ctx context.Context, tx pgx.Tx) error {
		return g.Scope(ctx, tx, rbac.ScopeOp{Operation: opOf(perm)}, scopes)
	}
}

func global(perm rbac.Permission) call {
	return func(g *rbacstore.Gate, ctx context.Context, tx pgx.Tx) error {
		return g.Global(ctx, tx, rbac.GlobalOp{Operation: opOf(perm)})
	}
}

// bulk passes when every id is allowed.
func bulk(perm rbac.Permission, ids ...entity.RuntimeID) call {
	return func(g *rbacstore.Gate, ctx context.Context, tx pgx.Tx) error {
		d, err := g.Bulk(ctx, tx, rbac.BulkOp{Operation: opOf(perm)}, ids)
		if err != nil {
			return err
		}
		if len(d.Denied) != 0 {
			return errcode.NewEntity(typeFolder, errcode.Update, errcode.Forbidden)
		}
		return nil
	}
}

// TestGateDecidesByTheGraph follows the validators of origin/main under
// ai.backend.manager.actions.v2: single_entity, bulk, relation, scope and global_scope.
func TestGateDecidesByTheGraph(t *testing.T) {
	pool := newReaderPool(t)
	cases := []struct {
		name    string
		role    rbac.SystemRole
		build   func(f *graphFixture, globalID entity.RuntimeID) call
		allowed bool
	}{
		{
			name: "single: own covers the bit",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(sn, en, false)
				f.grant(scope, "active", typeFolder, read, update)
				return single(e, update)
			},
			allowed: true,
		},
		{
			name: "single: own lacks the bit",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				scope, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(sn, en, false)
				f.grant(scope, "active", typeFolder, read)
				return single(e, update)
			},
		},
		{
			name: "single: govern cap clips the bit",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				governor, _ := f.node(typeDomain)
				_, sn := f.node(typeProject)
				e, en := f.node(typeFolder)
				f.own(sn, en, false)
				f.govern(sn, governorNode(f, governor), capOf(read))
				f.grant(governor, "active", typeFolder, read, update)
				return single(e, update)
			},
		},
		{
			name: "single: no role",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				e, _ := f.node(typeFolder)
				return single(e, read)
			},
		},
		{
			name: "single: monitor passes a read without a role",
			role: rbac.Monitor,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				e, _ := f.node(typeFolder)
				return single(e, read)
			},
			allowed: true,
		},
		{
			name: "single: monitor holds no update bit without a role",
			role: rbac.Monitor,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				e, _ := f.node(typeFolder)
				return single(e, update)
			},
		},
		{
			name: "single: monitor holds no soft delete bit without a role",
			role: rbac.Monitor,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				e, _ := f.node(typeFolder)
				return single(e, rbac.PermissionSoftDelete)
			},
		},
		{
			name: "bulk: monitor passes a read without a role",
			role: rbac.Monitor,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				a, _ := f.node(typeFolder)
				b, _ := f.node(typeFolder)
				return bulk(read, a, b)
			},
			allowed: true,
		},
		{
			name: "bulk: monitor holds no update bit without a role",
			role: rbac.Monitor,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				a, _ := f.node(typeFolder)
				return bulk(update, a)
			},
		},
		{
			name: "bulk: monitor holds no create bit without a role",
			role: rbac.Monitor,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				a, _ := f.node(typeFolder)
				return bulk(rbac.PermissionCreate, a)
			},
		},
		{
			name: "single: entity without a node",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				return single(f.bare(typeFolder), read)
			},
		},
		{
			name: "single: superadmin passes an entity with a node",
			role: rbac.Superadmin,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				e, _ := f.node(typeFolder)
				return single(e, rbac.PermissionHardDelete)
			},
			allowed: true,
		},
		{
			name: "single: superadmin passes an entity without a node",
			role: rbac.Superadmin,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				return single(f.bare(typeFolder), update)
			},
			allowed: true,
		},
		{
			name: "bulk: every id covered",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				scope, sn := f.node(typeProject)
				a, an := f.node(typeFolder)
				b, bn := f.node(typeFolder)
				f.own(sn, an, false)
				f.own(sn, bn, false)
				f.grant(scope, "active", typeFolder, update)
				return bulk(update, a, b)
			},
			allowed: true,
		},
		{
			name: "bulk: one id lacks the bit",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				scope, sn := f.node(typeProject)
				a, an := f.node(typeFolder)
				b, _ := f.node(typeFolder)
				f.own(sn, an, false)
				f.grant(scope, "active", typeFolder, update)
				return bulk(update, a, b)
			},
		},
		{
			name: "bulk: superadmin passes an id without a node",
			role: rbac.Superadmin,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				return bulk(update, f.bare(typeFolder))
			},
			allowed: true,
		},
		{
			name: "relation: both ends covered",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				scope, sn := f.node(typeProject)
				a, an := f.node(typeFolder)
				b, bn := f.node(typeFolder)
				f.own(sn, an, false)
				f.own(sn, bn, false)
				f.grant(scope, "active", typeFolder, update)
				return relation(a, b, update)
			},
			allowed: true,
		},
		{
			name: "relation: one end lacks the bit",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				scope, sn := f.node(typeProject)
				a, an := f.node(typeFolder)
				b, _ := f.node(typeFolder)
				f.own(sn, an, false)
				f.grant(scope, "active", typeFolder, update)
				return relation(a, b, update)
			},
		},
		{
			name: "scope: every scope governed",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				a, _ := f.node(typeProject)
				b, _ := f.node(typeProject)
				f.grant(a, "active", typeFolder, create)
				f.grant(b, "active", typeFolder, create)
				return scope(create, a, b)
			},
			allowed: true,
		},
		{
			name: "scope: one scope not governed",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				a, _ := f.node(typeProject)
				b, _ := f.node(typeProject)
				f.grant(a, "active", typeFolder, create)
				return scope(create, a, b)
			},
		},
		{
			name: "scope: govern cap clips the bit",
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				parent, _ := f.node(typeDomain)
				s, sn := f.node(typeProject)
				f.govern(sn, governorNode(f, parent), capOf(read))
				f.grant(parent, "active", typeFolder, read, create)
				return scope(create, s)
			},
		},
		{
			name: "scope: monitor passes a read without a role",
			role: rbac.Monitor,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				s, _ := f.node(typeProject)
				return scope(read, s)
			},
			allowed: true,
		},
		{
			name: "scope: monitor holds no create bit without a role",
			role: rbac.Monitor,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				s, _ := f.node(typeProject)
				return scope(create, s)
			},
		},
		{
			name: "relation: monitor passes a read without a role",
			role: rbac.Monitor,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				a, _ := f.node(typeFolder)
				b, _ := f.node(typeFolder)
				return relation(a, b, read)
			},
			allowed: true,
		},
		{
			name: "relation: monitor holds no update bit without a role",
			role: rbac.Monitor,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				a, _ := f.node(typeFolder)
				b, _ := f.node(typeFolder)
				return relation(a, b, update)
			},
		},
		{
			name: "relation: monitor holds no soft delete bit without a role",
			role: rbac.Monitor,
			build: func(f *graphFixture, _ entity.RuntimeID) call {
				a, _ := f.node(typeFolder)
				b, _ := f.node(typeFolder)
				return relation(a, b, rbac.PermissionSoftDelete)
			},
		},
		{
			name: "global: govern on the global singleton covers the bit",
			build: func(f *graphFixture, globalID entity.RuntimeID) call {
				f.grant(globalID, "active", typeFolder, create)
				return global(create)
			},
			allowed: true,
		},
		{
			name: "global: govern on the global singleton lacks the bit",
			build: func(f *graphFixture, globalID entity.RuntimeID) call {
				f.grant(globalID, "active", typeFolder, read)
				return global(create)
			},
		},
		{
			name: "global: no role",
			build: func(_ *graphFixture, _ entity.RuntimeID) call {
				return global(read)
			},
		},
		{
			name:  "global: monitor passes a read",
			role:  rbac.Monitor,
			build: func(_ *graphFixture, _ entity.RuntimeID) call { return global(read) },

			allowed: true,
		},
		{
			name:  "global: monitor is refused a write",
			role:  rbac.Monitor,
			build: func(_ *graphFixture, _ entity.RuntimeID) call { return global(update) },
		},
		{
			name: "global: monitor with a role passes the bit it holds",
			role: rbac.Monitor,
			build: func(f *graphFixture, globalID entity.RuntimeID) call {
				f.grant(globalID, "active", typeFolder, update)
				return global(update)
			},
			allowed: true,
		},
		{
			name:    "global: superadmin passes",
			role:    rbac.Superadmin,
			build:   func(_ *graphFixture, _ entity.RuntimeID) call { return global(rbac.PermissionHardDelete) },
			allowed: true,
		},
	}
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	g := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, pool)
			run := c.build(f, singletons.Global)
			ctx := withUser(t.Context(), f.actorUser(c.role))
			err := dbtest.InTx(t, pool, func(tx pgx.Tx) error { return run(g, ctx, tx) })
			if c.allowed && err != nil {
				t.Fatalf("refused: %v", err)
			}
			if !c.allowed && !errors.Is(err, errcode.Forbidden) {
				t.Fatalf("got %v, want Forbidden", err)
			}
		})
	}
}

func TestLoadSingletons(t *testing.T) {
	pool := newReaderPool(t)
	s, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	if s.Global.Type != rbacstore.GlobalType || s.Public.Type != rbacstore.GlobalType || s.Global == s.Public {
		t.Fatalf("singletons = %+v, want two ids of type %s", s, rbacstore.GlobalType)
	}
	if _, err := pool.Exec(t.Context(), `DELETE FROM virtual_entities WHERE entity_type = 'global' AND entity_id = $1`, s.Public.UUID); err != nil {
		t.Fatal(err)
	}
	if _, err := rbacstore.LoadSingletons(t.Context(), pool); err == nil {
		t.Fatal("LoadSingletons without the public node error = nil, want an error")
	}
}

// A public operation is a Scope decision on the public singleton.
func TestPublicIsAScope(t *testing.T) {
	pool := newReaderPool(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	g := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	granted := newFixture(t, pool)
	granted.grant(g.PublicID(), "active", typeFolder, read)
	if err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		return scope(read, g.PublicID())(g, withUser(t.Context(), granted.actorUser(rbac.User)), tx)
	}); err != nil {
		t.Fatalf("a user governing the public scope: %v", err)
	}
	other := newFixture(t, pool)
	err = dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		return scope(read, g.PublicID())(g, withUser(t.Context(), other.actorUser(rbac.User)), tx)
	})
	if !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("a user without a role on the public scope: got %v, want Forbidden", err)
	}
}

// ScopeEach decides each scope on its own: a refused scope is in Denied, not an error.
func TestScopeEachDecidesEachScopeByTheGraph(t *testing.T) {
	pool := newReaderPool(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	g := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	each := func(f *graphFixture, role rbac.SystemRole, perm rbac.Permission, scopes ...entity.RuntimeID) (rbac.BulkDecision, error) {
		return dbtest.InTxValue(t, pool, func(tx pgx.Tx) (rbac.BulkDecision, error) {
			return g.ScopeEach(withUser(t.Context(), f.actorUser(role)), tx, rbac.ScopeOp{Operation: opOf(perm)}, scopes)
		})
	}
	t.Run("one scope governed, the other not", func(t *testing.T) {
		f := newFixture(t, pool)
		a, _ := f.node(typeProject)
		b, _ := f.node(typeProject)
		f.grant(a, "active", typeFolder, read)
		d, err := each(f, rbac.User, read, b, a)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Allowed) != 1 || d.Allowed[0] != a || len(d.Denied) != 1 || d.Denied[0] != b {
			t.Fatalf("decision = %+v, want %v allowed and %v denied", d, a, b)
		}
	})
	t.Run("the scopes keep the input order", func(t *testing.T) {
		f := newFixture(t, pool)
		a, _ := f.node(typeProject)
		b, _ := f.node(typeProject)
		c, _ := f.node(typeProject)
		f.grant(a, "active", typeFolder, read)
		f.grant(c, "active", typeFolder, read)
		d, err := each(f, rbac.User, read, c, b, a)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Allowed) != 2 || d.Allowed[0] != c || d.Allowed[1] != a || len(d.Denied) != 1 || d.Denied[0] != b {
			t.Fatalf("decision = %+v", d)
		}
	})
	t.Run("a scope that holds a lower bit is denied", func(t *testing.T) {
		f := newFixture(t, pool)
		a, _ := f.node(typeProject)
		f.grant(a, "active", typeFolder, read)
		d, err := each(f, rbac.User, update, a)
		if err != nil || len(d.Allowed) != 0 || len(d.Denied) != 1 {
			t.Fatalf("decision = %+v, %v", d, err)
		}
	})
	t.Run("a govern cap clips the bit of the scope", func(t *testing.T) {
		f := newFixture(t, pool)
		parent, _ := f.node(typeDomain)
		s, sn := f.node(typeProject)
		f.govern(sn, governorNode(f, parent), capOf(read))
		f.grant(parent, "active", typeFolder, read, create)
		d, err := each(f, rbac.User, create, s)
		if err != nil || len(d.Allowed) != 0 || len(d.Denied) != 1 {
			t.Fatalf("decision = %+v, %v", d, err)
		}
	})
	t.Run("a user with no role is denied everywhere", func(t *testing.T) {
		f := newFixture(t, pool)
		a, _ := f.node(typeProject)
		b, _ := f.node(typeProject)
		d, err := each(f, rbac.User, read, a, b)
		if err != nil || len(d.Allowed) != 0 || len(d.Denied) != 2 {
			t.Fatalf("decision = %+v, %v", d, err)
		}
	})
	t.Run("a superadmin passes every scope, a scope with no node included", func(t *testing.T) {
		f := newFixture(t, pool)
		a, _ := f.node(typeProject)
		d, err := each(f, rbac.Superadmin, rbac.PermissionHardDelete, a, f.bare(typeProject))
		if err != nil || len(d.Allowed) != 2 || len(d.Denied) != 0 {
			t.Fatalf("decision = %+v, %v", d, err)
		}
	})
	t.Run("a monitor passes a read and holds no write bit", func(t *testing.T) {
		f := newFixture(t, pool)
		a, _ := f.node(typeProject)
		d, err := each(f, rbac.Monitor, read, a)
		if err != nil || len(d.Allowed) != 1 {
			t.Fatalf("read: decision = %+v, %v", d, err)
		}
		d, err = each(f, rbac.Monitor, update, a)
		if err != nil || len(d.Denied) != 1 {
			t.Fatalf("update: decision = %+v, %v", d, err)
		}
	})
	t.Run("no acting user is unauthorized", func(t *testing.T) {
		_, err := g.ScopeEach(t.Context(), nil, rbac.ScopeOp{Operation: opOf(read)}, nil)
		if !errors.Is(err, errcode.Unauthorized) {
			t.Fatalf("got %v, want Unauthorized", err)
		}
	})
}

package rbacstore_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
)

// mapReader returns fixed bits. owned and governed are the whole answer of the reader.
type mapReader struct {
	owned, governed map[entity.RuntimeID]rbac.Permission
}

func (r mapReader) Owned(context.Context, pgx.Tx, requestctx.ActorUser, []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	return r.owned, nil
}

func (r mapReader) Governed(context.Context, pgx.Tx, requestctx.ActorUser, rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return r.governed, nil
}

// noReader fails when the Gate reads: a decision that must not read passes through it.
type noReader struct{}

func (noReader) Owned(context.Context, pgx.Tx, requestctx.ActorUser, []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, errors.New("the reader must not be called")
}

func (noReader) Governed(context.Context, pgx.Tx, requestctx.ActorUser, rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, errors.New("the reader must not be called")
}

func ctxOf(role rbac.SystemRole) context.Context {
	return withUser(context.Background(), requestctx.ActorUser{Role: role})
}

func newID() entity.RuntimeID {
	return entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
}

// shapesOf returns one call per Gate method for the operation, each deciding the id (the
// pair, the scope list) with the same entity.
func shapesOf(g *rbacstore.Gate, op rbac.Operation, id entity.RuntimeID) map[string]func(ctx context.Context) error {
	return map[string]func(ctx context.Context) error{
		"Single": func(ctx context.Context) error { return g.Single(ctx, nil, rbac.SingleOp{Operation: op}, id) },
		"Scope": func(ctx context.Context) error {
			return g.Scope(ctx, nil, rbac.ScopeOp{Operation: op}, []entity.RuntimeID{id})
		},
		"Relation": func(ctx context.Context) error {
			return g.Relation(ctx, nil, rbac.RelationOp{Operation: op}, []entity.RuntimeID{id, id})
		},
		"Global": func(ctx context.Context) error { return g.Global(ctx, nil, rbac.GlobalOp{Operation: op}) },
		"Bulk": func(ctx context.Context) error {
			d, err := g.Bulk(ctx, nil, rbac.BulkOp{Operation: op}, []entity.RuntimeID{id})
			if err != nil {
				return err
			}
			if len(d.Allowed) == 1 && len(d.Denied) == 0 {
				return nil
			}
			return errcode.NewEntity(op.EntityType, op.CodeOperation, errcode.Forbidden)
		},
	}
}

func TestSuperadminPassesEveryShapeWithoutReading(t *testing.T) {
	g := rbacstore.NewGate(noReader{}, rbacstore.Singletons{})
	op := rbac.Operation{EntityType: "domain", Permission: rbac.PermissionUpdate, CodeOperation: errcode.Update}
	for name, call := range shapesOf(g, op, newID()) {
		t.Run(name, func(t *testing.T) {
			if err := call(ctxOf(rbac.Superadmin)); err != nil {
				t.Fatalf("superadmin refused: %v", err)
			}
		})
	}
}

func TestNoActingUserIsUnauthorized(t *testing.T) {
	g := rbacstore.NewGate(noReader{}, rbacstore.Singletons{})
	op := rbac.Operation{EntityType: "domain", Permission: rbac.PermissionRead, CodeOperation: errcode.Read}
	for name, call := range shapesOf(g, op, newID()) {
		t.Run(name+"/no actor", func(t *testing.T) {
			if err := call(context.Background()); !errors.Is(err, errcode.Unauthorized) {
				t.Fatalf("got %v, want Unauthorized", err)
			}
		})
		t.Run(name+"/the worker", func(t *testing.T) {
			if err := call(requestctx.WithActor(context.Background(), requestctx.WorkerActor())); !errors.Is(err, errcode.Unauthorized) {
				t.Fatalf("got %v, want Unauthorized", err)
			}
		})
		t.Run(name+"/unknown role", func(t *testing.T) {
			if err := call(ctxOf(rbac.RoleUnknown)); !errors.Is(err, errcode.Unauthorized) {
				t.Fatalf("got %v, want Unauthorized", err)
			}
		})
	}
}

func TestMonitorPassesAGlobalReadOnly(t *testing.T) {
	g := rbacstore.NewGate(noReader{}, rbacstore.Singletons{})
	read := rbac.GlobalOp{Operation: rbac.Operation{EntityType: "domain", Permission: rbac.PermissionRead, CodeOperation: errcode.Search}}
	if err := g.Global(ctxOf(rbac.Monitor), nil, read); err != nil {
		t.Fatalf("monitor read refused: %v", err)
	}
}

func TestShapesDecideByTheBitsRead(t *testing.T) {
	a, b := newID(), newID()
	update := rbac.Operation{EntityType: "domain", Permission: rbac.PermissionUpdate, CodeOperation: errcode.Update}
	full := map[entity.RuntimeID]rbac.Permission{a: rbac.PermissionUpdate | rbac.PermissionRead, b: rbac.PermissionUpdate}
	readOnly := map[entity.RuntimeID]rbac.Permission{a: rbac.PermissionRead, b: rbac.PermissionUpdate}
	missing := map[entity.RuntimeID]rbac.Permission{a: rbac.PermissionUpdate}
	user := ctxOf(rbac.User)

	tests := []struct {
		name string
		bits map[entity.RuntimeID]rbac.Permission
		call func(g *rbacstore.Gate) error
		want bool
	}{
		{"single covered", full, func(g *rbacstore.Gate) error { return g.Single(user, nil, rbac.SingleOp{Operation: update}, a) }, true},
		{"single bit missing", readOnly, func(g *rbacstore.Gate) error { return g.Single(user, nil, rbac.SingleOp{Operation: update}, a) }, false},
		{"single absent", nil, func(g *rbacstore.Gate) error { return g.Single(user, nil, rbac.SingleOp{Operation: update}, a) }, false},
		{"scope all covered", full, func(g *rbacstore.Gate) error {
			return g.Scope(user, nil, rbac.ScopeOp{Operation: update}, []entity.RuntimeID{a, b})
		}, true},
		{"scope one refused", readOnly, func(g *rbacstore.Gate) error {
			return g.Scope(user, nil, rbac.ScopeOp{Operation: update}, []entity.RuntimeID{b, a})
		}, false},
		{"scope none named", nil, func(g *rbacstore.Gate) error { return g.Scope(user, nil, rbac.ScopeOp{Operation: update}, nil) }, true},
		{"relation both ends", full, func(g *rbacstore.Gate) error {
			return g.Relation(user, nil, rbac.RelationOp{Operation: update}, []entity.RuntimeID{a, b})
		}, true},
		{"relation one end refused", missing, func(g *rbacstore.Gate) error {
			return g.Relation(user, nil, rbac.RelationOp{Operation: update}, []entity.RuntimeID{a, b})
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := rbacstore.NewGate(mapReader{owned: tt.bits, governed: tt.bits}, rbacstore.Singletons{})
			err := tt.call(g)
			if tt.want && err != nil {
				t.Fatalf("refused: %v", err)
			}
			if !tt.want && !errors.Is(err, errcode.Forbidden) {
				t.Fatalf("got %v, want Forbidden", err)
			}
		})
	}
}

func TestBulkSplitsByTheBitsRead(t *testing.T) {
	a, b, c := newID(), newID(), newID()
	ids := []entity.RuntimeID{b, a, c, b}
	op := rbac.BulkOp{Operation: rbac.Operation{EntityType: "domain", Permission: rbac.PermissionUpdate}}
	g := rbacstore.NewGate(mapReader{owned: map[entity.RuntimeID]rbac.Permission{
		a: rbac.PermissionUpdate,
		b: rbac.PermissionRead,
	}}, rbacstore.Singletons{})

	d, err := g.Bulk(ctxOf(rbac.User), nil, op, ids)
	if err != nil {
		t.Fatal(err)
	}
	if want := []entity.RuntimeID{a}; !slices.Equal(d.Allowed, want) {
		t.Errorf("Allowed = %v, want %v", d.Allowed, want)
	}
	if want := []entity.RuntimeID{b, c, b}; !slices.Equal(d.Denied, want) {
		t.Errorf("Denied = %v, want %v", d.Denied, want)
	}
}

func TestBulkOfASuperadminKeepsOrderAndDuplicates(t *testing.T) {
	g := rbacstore.NewGate(noReader{}, rbacstore.Singletons{})
	a, b := newID(), newID()
	ids := []entity.RuntimeID{b, a, b}
	op := rbac.BulkOp{Operation: rbac.Operation{EntityType: "domain", Permission: rbac.PermissionRead}}

	d, err := g.Bulk(ctxOf(rbac.Superadmin), nil, op, ids)
	if err != nil || !slices.Equal(d.Allowed, ids) || len(d.Denied) != 0 {
		t.Fatalf("superadmin: %+v err=%v", d, err)
	}
}

func TestPartitionSplitsMixed(t *testing.T) {
	var ids []entity.RuntimeID
	for range 5 {
		ids = append(ids, entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())})
	}
	ids = append(ids, ids[1])
	allowed := map[entity.RuntimeID]struct{}{ids[1]: {}, ids[3]: {}}

	d := rbacstore.Partition(ids, allowed)
	if want := []entity.RuntimeID{ids[1], ids[3], ids[1]}; !slices.Equal(d.Allowed, want) {
		t.Errorf("Allowed = %v, want %v", d.Allowed, want)
	}
	if want := []entity.RuntimeID{ids[0], ids[2], ids[4]}; !slices.Equal(d.Denied, want) {
		t.Errorf("Denied = %v, want %v", d.Denied, want)
	}
}

func TestRefusalCodeFollowsOperation(t *testing.T) {
	g := rbacstore.NewGate(mapReader{}, rbacstore.Singletons{})
	tests := []struct {
		code errcode.Operation
		perm rbac.Permission
	}{
		{errcode.Read, rbac.PermissionRead},
		{errcode.Search, rbac.PermissionRead},
		{errcode.Update, rbac.PermissionUpdate},
		{errcode.Create, rbac.PermissionCreate},
		{errcode.SoftDelete, rbac.PermissionSoftDelete},
		{errcode.Restore, rbac.PermissionSoftDelete},
		{errcode.Purge, rbac.PermissionHardDelete},
	}
	id := newID()
	for _, tt := range tests {
		op := rbac.SingleOp{Operation: rbac.Operation{EntityType: "domain", Permission: tt.perm, CodeOperation: tt.code}}
		for name, ctx := range map[string]context.Context{"forbidden": ctxOf(rbac.User), "unauthorized": context.Background()} {
			err := g.Single(ctx, nil, op, id)
			var e *errcode.Error
			if want := "domain_" + string(tt.code) + "_" + name; !errors.As(err, &e) || e.Code() != want {
				t.Errorf("%s: got %v, want code %s", tt.code, err, want)
			}
		}
	}
}

func TestMonitorPassesUnrestrictedOnlyForARead(t *testing.T) {
	g := rbacstore.NewGate(noReader{}, rbacstore.Singletons{})
	for perm, want := range map[rbac.Permission]bool{
		rbac.PermissionRead:       true,
		rbac.PermissionUpdate:     false,
		rbac.PermissionCreate:     false,
		rbac.PermissionSoftDelete: false,
	} {
		op := rbac.Operation{EntityType: "domain", Permission: perm, CodeOperation: errcode.Read}
		got, err := g.Unrestricted(ctxOf(rbac.Monitor), op)
		if err != nil || got != want {
			t.Errorf("permission %v: got %v, %v, want %v", perm, got, err, want)
		}
	}
}

func TestMonitorPassesScopeAndRelationOnlyForARead(t *testing.T) {
	g := rbacstore.NewGate(noReader{}, rbacstore.Singletons{})
	id := newID()
	for perm, want := range map[rbac.Permission]bool{
		rbac.PermissionRead:       true,
		rbac.PermissionCreate:     false,
		rbac.PermissionUpdate:     false,
		rbac.PermissionSoftDelete: false,
	} {
		op := rbac.Operation{EntityType: "domain", Permission: perm, CodeOperation: errcode.Read}
		calls := map[string]func() error{
			"Scope": func() error {
				return g.Scope(ctxOf(rbac.Monitor), nil, rbac.ScopeOp{Operation: op}, []entity.RuntimeID{id})
			},
			"Relation": func() error {
				return g.Relation(ctxOf(rbac.Monitor), nil, rbac.RelationOp{Operation: op}, []entity.RuntimeID{id, id})
			},
		}
		for name, call := range calls {
			err := call()
			if want && err != nil {
				t.Errorf("%s %v: monitor refused: %v", name, perm, err)
			}
			if !want && err == nil {
				t.Errorf("%s %v: monitor passed a write without the reader", name, perm)
			}
		}
	}
}

// withUser returns a context with a user actor that requested and runs as u.
func withUser(ctx context.Context, u requestctx.ActorUser) context.Context {
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func TestSelfOnlyPassesTheUserItselfAndASuperadmin(t *testing.T) {
	self, other := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	full := rbac.PermissionFull()
	g := rbacstore.NewGate(mapReader{owned: map[entity.RuntimeID]rbac.Permission{self.Runtime(): full, other.Runtime(): full}}, rbacstore.Singletons{})
	for _, tc := range []struct {
		name       string
		role       rbac.SystemRole
		permission rbac.Permission
		id         entity.UserID
		passes     bool
	}{
		{"a user on itself", rbac.User, rbac.PermissionUpdate, self, true},
		{"a user with the bits on another", rbac.User, rbac.PermissionRead, other, false},
		{"a monitor reading itself", rbac.Monitor, rbac.PermissionRead, self, true},
		{"a monitor reading another", rbac.Monitor, rbac.PermissionRead, other, false},
		{"a superadmin on another", rbac.Superadmin, rbac.PermissionUpdate, other, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op := rbac.Operation{EntityType: "user", Permission: tc.permission, CodeOperation: errcode.Read, SelfOnly: true}
			ctx := withUser(context.Background(), requestctx.ActorUser{ID: self, Role: tc.role})
			err := g.Single(ctx, nil, rbac.SingleOp{Operation: op}, tc.id.Runtime())
			if (err == nil) != tc.passes || (err != nil && !errors.Is(err, errcode.Forbidden)) {
				t.Errorf("Single = %v, want passes=%t", err, tc.passes)
			}
			d, err := g.Bulk(ctx, nil, rbac.BulkOp{Operation: op}, []entity.RuntimeID{tc.id.Runtime()})
			if err != nil || (len(d.Allowed) == 1) != tc.passes || len(d.Allowed)+len(d.Denied) != 1 {
				t.Errorf("Bulk = %+v, %v; want passes=%t", d, err, tc.passes)
			}
			all, err := g.Unrestricted(ctx, op)
			if err != nil || all != (tc.role == rbac.Superadmin) {
				t.Errorf("Unrestricted = %t, %v", all, err)
			}
		})
	}
}

// The gate decides for the user the request runs as, not for the requester.
func TestGateDecidesForTheActingUser(t *testing.T) {
	g := rbacstore.NewGate(mapReader{}, rbacstore.Singletons{})
	op := rbac.Operation{EntityType: "domain", Permission: rbac.PermissionUpdate, CodeOperation: errcode.Update}
	admin := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	user := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.User}
	asUser := requestctx.WithActor(context.Background(), requestctx.UserActor(admin, user))
	if err := g.Single(asUser, nil, rbac.SingleOp{Operation: op}, newID()); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("a superadmin acting as a user: got %v, want Forbidden", err)
	}
	asAdmin := requestctx.WithActor(context.Background(), requestctx.UserActor(user, admin))
	if err := g.Single(asAdmin, nil, rbac.SingleOp{Operation: op}, newID()); err != nil {
		t.Fatalf("a user acting as a superadmin: got %v, want a pass", err)
	}
}

// Superadmin passes only the role superadmin, and does not read the permission graph.
func TestSuperadminGateAdmitsOnlyTheSuperadminRole(t *testing.T) {
	g := rbacstore.NewGate(noReader{}, rbacstore.Singletons{})
	op := rbac.SuperadminOp{Operation: rbac.Operation{EntityType: "user", Permission: rbac.PermissionUpdate, CodeOperation: errcode.Update}}
	if err := g.Superadmin(ctxOf(rbac.Superadmin), op); err != nil {
		t.Fatalf("superadmin refused: %v", err)
	}
	for _, role := range []rbac.SystemRole{rbac.Monitor, rbac.User} {
		if err := g.Superadmin(ctxOf(role), op); !errors.Is(err, errcode.Forbidden) {
			t.Fatalf("role %d: got %v, want Forbidden", role, err)
		}
	}
	if err := g.Superadmin(context.Background(), op); !errors.Is(err, errcode.Unauthorized) {
		t.Fatalf("no actor: got %v, want Unauthorized", err)
	}
	readOp := rbac.SuperadminOp{Operation: rbac.Operation{EntityType: "user", Permission: rbac.PermissionRead, CodeOperation: errcode.Read}}
	if err := g.Superadmin(ctxOf(rbac.Monitor), readOp); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("a monitor on a read: got %v, want Forbidden", err)
	}
}

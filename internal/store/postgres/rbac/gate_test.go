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
	rbacstore "github.com/lablup/backend.ai/internal/store/postgres/rbac"
)

type noReader struct{}

func (noReader) Owned(context.Context, pgx.Tx, rbac.Principal, []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, errors.New("the reader must not be called")
}

func (noReader) Governed(context.Context, pgx.Tx, rbac.Principal, rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, errors.New("the reader must not be called")
}

func ctxOf(role rbac.SystemRole) context.Context {
	return rbac.WithPrincipal(context.Background(), rbac.Principal{Role: role})
}

func TestGateDecisions(t *testing.T) {
	g := rbacstore.NewGate(noReader{})
	id := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	ids := []entity.RuntimeID{id}
	op := rbac.Operation{EntityType: "domain", Permission: rbac.PermissionUpdate, ActionName: "update"}

	shapes := map[string]func(ctx context.Context) error{
		"Single":   func(ctx context.Context) error { return g.Single(ctx, nil, op, id) },
		"Scope":    func(ctx context.Context) error { return g.Scope(ctx, nil, op, ids) },
		"Relation": func(ctx context.Context) error { return g.Relation(ctx, nil, op, rbacstore.Pair{From: id, To: id}) },
		"Global":   func(ctx context.Context) error { return g.Global(ctx, op) },
		"Public":   func(ctx context.Context) error { return g.Public(ctx, op) },
		"Bulk": func(ctx context.Context) error {
			d, err := g.Bulk(ctx, nil, op, ids)
			if err != nil {
				return err
			}
			if len(d.Allowed) == 1 && len(d.Denied) == 0 {
				return nil
			}
			return errcode.NewEntity("domain", errcode.Update, errcode.Forbidden)
		},
	}
	for name, call := range shapes {
		t.Run(name+"/superadmin", func(t *testing.T) {
			if err := call(ctxOf(rbac.Superadmin)); err != nil {
				t.Fatalf("superadmin refused: %v", err)
			}
		})
		for _, role := range []rbac.SystemRole{rbac.Monitor, rbac.User} {
			t.Run(name+"/refused", func(t *testing.T) {
				if err := call(ctxOf(role)); !errors.Is(err, errcode.Forbidden) {
					t.Fatalf("role %d: got %v, want Forbidden", role, err)
				}
			})
		}
		t.Run(name+"/no principal", func(t *testing.T) {
			if err := call(context.Background()); !errors.Is(err, errcode.Unauthorized) {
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

func TestBulkSplitsByDecision(t *testing.T) {
	g := rbacstore.NewGate(noReader{})
	ids := []entity.RuntimeID{{Type: "domain", UUID: uuid.Must(uuid.NewV7())}, {Type: "domain", UUID: uuid.Must(uuid.NewV7())}}
	op := rbac.Operation{EntityType: "domain", Permission: rbac.PermissionRead}

	d, err := g.Bulk(ctxOf(rbac.User), nil, op, ids)
	if err != nil || len(d.Allowed) != 0 || len(d.Denied) != 2 {
		t.Fatalf("user: %+v err=%v", d, err)
	}
	d, err = g.Bulk(ctxOf(rbac.Superadmin), nil, op, ids)
	if err != nil || len(d.Allowed) != 2 || len(d.Denied) != 0 {
		t.Fatalf("superadmin: %+v err=%v", d, err)
	}
	if _, err := g.Bulk(context.Background(), nil, op, ids); !errors.Is(err, errcode.Unauthorized) {
		t.Fatalf("no principal: got %v, want Unauthorized", err)
	}
}

func TestBulkKeepsOrderAndDuplicates(t *testing.T) {
	g := rbacstore.NewGate(noReader{})
	a := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	b := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	ids := []entity.RuntimeID{b, a, b}
	op := rbac.Operation{EntityType: "domain", Permission: rbac.PermissionRead}

	d, err := g.Bulk(ctxOf(rbac.Superadmin), nil, op, ids)
	if err != nil || !slices.Equal(d.Allowed, ids) || len(d.Denied) != 0 {
		t.Fatalf("superadmin: %+v err=%v", d, err)
	}
	d, err = g.Bulk(ctxOf(rbac.User), nil, op, ids)
	if err != nil || !slices.Equal(d.Denied, ids) || len(d.Allowed) != 0 {
		t.Fatalf("user: %+v err=%v", d, err)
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

func TestRefusalCodeFollowsPermission(t *testing.T) {
	g := rbacstore.NewGate(noReader{})
	tests := []struct {
		perm rbac.Permission
		want string
	}{
		{rbac.PermissionRead, "domain_read_forbidden"},
		{rbac.PermissionUpdate, "domain_update_forbidden"},
		{rbac.PermissionCreate, "domain_create_forbidden"},
		{rbac.PermissionSoftDelete, "domain_soft-delete_forbidden"},
		{rbac.PermissionHardDelete, "domain_purge_forbidden"},
	}
	for _, tt := range tests {
		err := g.Global(ctxOf(rbac.User), rbac.Operation{EntityType: "domain", Permission: tt.perm})
		var e *errcode.Error
		if !errors.As(err, &e) || e.Code() != tt.want {
			t.Errorf("permission %d: got %v, want code %s", tt.perm, err, tt.want)
		}
	}
}

package rbacsvc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	rbacsvc "github.com/lablup/backend.ai/internal/service/rbac"
)

type noReader struct{}

func (noReader) Owned(context.Context, rbac.Principal, []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, errors.New("the reader must not be called")
}

func (noReader) Governed(context.Context, rbac.Principal, entity.Type, []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, errors.New("the reader must not be called")
}

func ctxOf(role rbac.SystemRole) context.Context {
	return rbac.WithPrincipal(context.Background(), rbac.Principal{Role: role})
}

func TestGateDecisions(t *testing.T) {
	g := rbacsvc.NewGate(noReader{})
	id := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	ids := []entity.RuntimeID{id}
	op := rbac.Operation{EntityType: "domain", Permission: rbac.PermissionUpdate, ActionName: "update"}

	shapes := map[string]func(ctx context.Context) error{
		"Single":   func(ctx context.Context) error { return g.Single(ctx, op, id) },
		"Scope":    func(ctx context.Context) error { return g.Scope(ctx, op, ids) },
		"Relation": func(ctx context.Context) error { return g.Relation(ctx, op, id, id) },
		"Global":   func(ctx context.Context) error { return g.Global(ctx, op) },
		"Public":   func(ctx context.Context) error { return g.Public(ctx, op) },
		"Bulk": func(ctx context.Context) error {
			allowed, denied, err := g.Bulk(ctx, op, ids)
			if err != nil {
				return err
			}
			if len(allowed) == 1 && len(denied) == 0 {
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
	g := rbacsvc.NewGate(noReader{})
	ids := []entity.RuntimeID{{Type: "domain", UUID: uuid.Must(uuid.NewV7())}, {Type: "domain", UUID: uuid.Must(uuid.NewV7())}}
	op := rbac.Operation{EntityType: "domain", Permission: rbac.PermissionRead}

	allowed, denied, err := g.Bulk(ctxOf(rbac.User), op, ids)
	if err != nil || len(allowed) != 0 || len(denied) != 2 {
		t.Fatalf("user: allowed=%v denied=%v err=%v", allowed, denied, err)
	}
	allowed, denied, err = g.Bulk(ctxOf(rbac.Superadmin), op, ids)
	if err != nil || len(allowed) != 2 || len(denied) != 0 {
		t.Fatalf("superadmin: allowed=%v denied=%v err=%v", allowed, denied, err)
	}
	if _, _, err := g.Bulk(context.Background(), op, ids); !errors.Is(err, errcode.Unauthorized) {
		t.Fatalf("no principal: got %v, want Unauthorized", err)
	}
}

func TestRefusalCodeFollowsPermission(t *testing.T) {
	g := rbacsvc.NewGate(noReader{})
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

package rbac_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func TestPrincipalContext(t *testing.T) {
	if _, ok := rbac.PrincipalFrom(context.Background()); ok {
		t.Fatal("expected no principal")
	}
	want := rbac.Principal{
		UserID:   entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())),
		Role:     rbac.Monitor,
		DomainID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())),
	}
	got, ok := rbac.PrincipalFrom(rbac.WithPrincipal(context.Background(), want))
	if !ok || got != want {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestZeroRoleIsNoRole(t *testing.T) {
	var p rbac.Principal
	if p.Role != rbac.RoleUnknown {
		t.Fatalf("zero role = %d", p.Role)
	}
	for _, r := range []rbac.SystemRole{rbac.Superadmin, rbac.Monitor, rbac.User} {
		if p.Role == r {
			t.Fatalf("zero role equals %d", r)
		}
	}
}

func TestPermissionBits(t *testing.T) {
	cases := map[rbac.Permission]uint16{
		rbac.PermissionRead:       1,
		rbac.PermissionUpdate:     2,
		rbac.PermissionCreate:     4,
		rbac.PermissionSoftDelete: 8,
		rbac.PermissionHardDelete: 16,
	}
	for p, bit := range cases {
		if uint16(p) != bit {
			t.Errorf("permission %d, want bit %d", p, bit)
		}
	}
	if rbac.PermissionFull() != 31 {
		t.Fatalf("full = %d", rbac.PermissionFull())
	}
}

func TestPermissionCovers(t *testing.T) {
	upsert := rbac.PermissionCreate | rbac.PermissionUpdate
	cases := []struct {
		name     string
		held     rbac.Permission
		required rbac.Permission
		want     bool
	}{
		{"holds the bit", rbac.PermissionRead, rbac.PermissionRead, true},
		{"lacks the bit", rbac.PermissionRead, rbac.PermissionUpdate, false},
		{"mask needs every bit", rbac.PermissionCreate, upsert, false},
		{"mask held whole", upsert | rbac.PermissionRead, upsert, true},
		{"nothing required", rbac.PermissionNone, rbac.PermissionNone, true},
	}
	for _, c := range cases {
		if got := c.held.Covers(c.required); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

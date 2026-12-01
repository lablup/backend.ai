package authz_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/authz"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

func TestPrincipalContext(t *testing.T) {
	if _, ok := authz.PrincipalFrom(context.Background()); ok {
		t.Fatal("expected no principal")
	}
	want := authz.Principal{
		UserID:   entity.NewID[entity.UserKind](uuid.New()),
		Role:     authz.Monitor,
		DomainID: entity.NewID[entity.DomainKind](uuid.New()),
	}
	got, ok := authz.PrincipalFrom(authz.WithPrincipal(context.Background(), want))
	if !ok || got != want {
		t.Fatalf("got %+v, %v", got, ok)
	}
}

func TestZeroRoleIsNoRole(t *testing.T) {
	var p authz.Principal
	if p.Role != authz.RoleUnknown {
		t.Fatalf("zero role = %d", p.Role)
	}
	for _, r := range []authz.SystemRole{authz.Superadmin, authz.Monitor, authz.User} {
		if p.Role == r {
			t.Fatalf("zero role equals %d", r)
		}
	}
}

func TestPermissionBits(t *testing.T) {
	cases := map[authz.Permission]uint16{
		authz.PermissionRead:       1,
		authz.PermissionUpdate:     2,
		authz.PermissionCreate:     4,
		authz.PermissionSoftDelete: 8,
		authz.PermissionHardDelete: 16,
	}
	for p, bit := range cases {
		if uint16(p) != bit {
			t.Errorf("permission %d, want bit %d", p, bit)
		}
	}
	if authz.PermissionFull() != 31 {
		t.Fatalf("full = %d", authz.PermissionFull())
	}
}

func TestPermissionCovers(t *testing.T) {
	upsert := authz.PermissionCreate | authz.PermissionUpdate
	cases := []struct {
		name     string
		held     authz.Permission
		required authz.Permission
		want     bool
	}{
		{"holds the bit", authz.PermissionRead, authz.PermissionRead, true},
		{"lacks the bit", authz.PermissionRead, authz.PermissionUpdate, false},
		{"mask needs every bit", authz.PermissionCreate, upsert, false},
		{"mask held whole", upsert | authz.PermissionRead, upsert, true},
		{"nothing required", authz.PermissionNone, authz.PermissionNone, true},
	}
	for _, c := range cases {
		if got := c.held.Covers(c.required); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

package userstore_test

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
)

func newUser(t *testing.T, e env) user.User {
	t.Helper()
	name := "u" + suffix()
	u, err := e.store.Create(e.admin, user.CreateInput{DomainID: newDomain(t, e.pool), Email: name + "@example.com", Username: name, Role: user.RoleUser, IsActive: true})
	skipLegacy(t, err)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestUpdateMyChangesTheFullNameOfTheActingUser(t *testing.T) {
	e := newEnv(t)
	u := newUser(t, e)
	got, err := e.store.UpdateMy(actorCtx(u.ID, rbac.Superadmin), user.MyUpdateInput{FullName: patch.Set("Kim")})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != u.ID || got.FullName == nil || *got.FullName != "Kim" {
		t.Fatalf("got %v, want the acting user with the full name Kim", got)
	}
}

func TestUpdateMyRejectsAListWithoutTheClientIPUnlessForced(t *testing.T) {
	e := newEnv(t)
	u := newUser(t, e)
	ctx := actorCtx(u.ID, rbac.Superadmin)
	other := patch.Set([]netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")})
	_, err := e.store.UpdateMy(ctx, user.MyUpdateInput{AllowedClientIPs: other})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("err = %v, want InvalidInput", err)
	}
	if _, err := e.store.UpdateMy(ctx, user.MyUpdateInput{AllowedClientIPs: other, Force: true}); err != nil {
		t.Fatal(err)
	}
}

func TestScopedSearchByDomainReturnsTheUsersOfTheDomain(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	for range 2 {
		name := "u" + suffix()
		_, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: user.RoleUser, IsActive: true})
		skipLegacy(t, err)
		if err != nil {
			t.Fatal(err)
		}
	}
	newUser(t, e)
	res, err := e.store.ScopedSearch(e.admin, []user.Scope{user.DomainScope(d)}, user.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 2 {
		t.Fatalf("total = %d, want 2", res.Total)
	}
}

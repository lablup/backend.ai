package userstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
)

func (e env) ownership(t *testing.T, id entity.UserID) bool {
	t.Helper()
	got, err := e.store.Get(e.admin, id)
	if err != nil {
		t.Fatal(err)
	}
	return got.EmailOwnershipVerified
}

func wantForbidden(t *testing.T, err error) {
	t.Helper()
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Kind != errcode.Forbidden {
		t.Fatalf("err = %v, want forbidden", err)
	}
}

func TestCreateBySuperadminVerifiesTheEmailOwnershipUnlessItSaysOtherwise(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	for name, tc := range map[string]struct {
		set  *bool
		want bool
	}{"left out": {nil, true}, "set to true": {ptr(true), true}, "set to false": {ptr(false), false}} {
		n := "u" + suffix()
		u, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: n + "@example.com", Username: n, EmailOwnershipVerified: tc.set})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if u.EmailOwnershipVerified != tc.want || e.ownership(t, u.ID) != tc.want {
			t.Errorf("%s: ownership = %v, want %v", name, u.EmailOwnershipVerified, tc.want)
		}
	}
}

func TestCreateByAnotherAdministratorLeavesTheEmailOwnershipUnverified(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	actor := e.actorWithCreate(t, d)
	n := "u" + suffix()
	u, err := e.store.Create(actor, user.CreateInput{DomainID: d, Email: n + "@example.com", Username: n})
	if err != nil {
		t.Fatal(err)
	}
	if u.EmailOwnershipVerified || e.ownership(t, u.ID) {
		t.Error("the ownership is verified, want unverified")
	}
}

func TestCreateSettingTheEmailOwnershipByAnotherAdministratorIsForbiddenAndCreatesNothing(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	actor := e.actorWithCreate(t, d)
	for _, v := range []bool{true, false} {
		n := "u" + suffix()
		_, err := e.store.Create(actor, user.CreateInput{DomainID: d, Email: n + "@example.com", Username: n, EmailOwnershipVerified: ptr(v)})
		wantForbidden(t, err)
		if c := e.count(t, `SELECT count(*) FROM users WHERE username = $1`, n); c != 0 {
			t.Errorf("users named %s = %d, want 0", n, c)
		}
	}
}

func TestPartialBulkCreateAppliesTheEmailOwnershipRulePerItem(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	actor := e.actorWithCreate(t, d)
	a, b := "u"+suffix(), "u"+suffix()
	res, err := e.store.PartialBulkCreate(actor, []user.CreateInput{
		{DomainID: d, Email: a + "@example.com", Username: a},
		{DomainID: d, Email: b + "@example.com", Username: b, EmailOwnershipVerified: ptr(true)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || res.Successes[0].EmailOwnershipVerified || len(res.Failed) != 1 || res.Failed[0].ID != 1 {
		t.Fatalf("result = %+v, want the first created unverified and the second failed", res)
	}
	wantForbidden(t, res.Failed[0].Err)
}

func TestUpdateOfTheEmailSetsTheOwnershipByTheRoleOfTheActor(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	domainAdmin := e.actorWith(t, d, rbac.PermissionRead, rbac.PermissionUpdate)
	for name, tc := range map[string]struct {
		actor  bool // true: a superadmin
		before bool
		want   bool
	}{
		"a superadmin verifies an unverified user": {true, false, true},
		"a superadmin keeps a verified user":       {true, true, true},
		"another administrator unverifies":         {false, true, false},
	} {
		n := "u" + suffix()
		u, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: n + "@example.com", Username: n, EmailOwnershipVerified: ptr(tc.before)})
		if err != nil {
			t.Fatal(err)
		}
		ctx := domainAdmin
		if tc.actor {
			ctx = e.admin
		}
		got, err := e.store.Update(ctx, u.ID, user.UpdateInput{Email: patch.Set("new-" + n + "@example.com")})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.EmailOwnershipVerified != tc.want || e.ownership(t, u.ID) != tc.want {
			t.Errorf("%s: ownership = %v, want %v", name, got.EmailOwnershipVerified, tc.want)
		}
	}
}

func TestUpdateOfTheEmailInTheLetterCaseOnlyKeepsTheOwnership(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	domainAdmin := e.actorWith(t, d, rbac.PermissionRead, rbac.PermissionUpdate)
	for name, tc := range map[string]struct {
		superadmin bool
		before     bool
	}{
		"another administrator on a verified user":    {false, true},
		"another administrator on an unverified user": {false, false},
		"a superadmin on an unverified user":          {true, false},
	} {
		n := "u" + suffix()
		u, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: n + "@example.com", Username: n, EmailOwnershipVerified: ptr(tc.before)})
		if err != nil {
			t.Fatal(err)
		}
		ctx := domainAdmin
		if tc.superadmin {
			ctx = e.admin
		}
		got, err := e.store.Update(ctx, u.ID, user.UpdateInput{Email: patch.Set(n + "@EXAMPLE.com")})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.Email != n+"@EXAMPLE.com" || got.EmailOwnershipVerified != tc.before {
			t.Errorf("%s: email %q ownership %v, want the new letter case and %v", name, got.Email, got.EmailOwnershipVerified, tc.before)
		}
	}
}

func TestUpdateWithoutTheEmailKeepsTheOwnership(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	domainAdmin := e.actorWith(t, d, rbac.PermissionRead, rbac.PermissionUpdate)
	u := e.create(t, d)
	got, err := e.store.Update(domainAdmin, u.ID, user.UpdateInput{FullName: patch.Set("Same Email")})
	if err != nil {
		t.Fatal(err)
	}
	if !got.EmailOwnershipVerified {
		t.Error("the ownership changed by an update that leaves the email out")
	}
}

func TestUpdateSetsTheOwnershipByASuperadminOnlyAndOverridesTheEmailRule(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	domainAdmin := e.actorWith(t, d, rbac.PermissionRead, rbac.PermissionUpdate)
	u := e.create(t, d)
	for _, v := range []bool{true, false} {
		_, err := e.store.Update(domainAdmin, u.ID, user.UpdateInput{EmailOwnershipVerified: patch.Set(v)})
		wantForbidden(t, err)
	}
	if !e.ownership(t, u.ID) {
		t.Fatal("a refused update changed the ownership")
	}
	n := "new-" + suffix() + "@example.com"
	got, err := e.store.Update(e.admin, u.ID, user.UpdateInput{Email: patch.Set(n), EmailOwnershipVerified: patch.Set(false)})
	if err != nil {
		t.Fatal(err)
	}
	if got.Email != n || got.EmailOwnershipVerified {
		t.Errorf("email %q ownership %v, want the new email and unverified", got.Email, got.EmailOwnershipVerified)
	}
	if _, err := e.store.Update(e.admin, u.ID, user.UpdateInput{EmailOwnershipVerified: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	if !e.ownership(t, u.ID) {
		t.Error("a superadmin did not verify the ownership")
	}
}

func TestUpdateRejectsANullEmailOwnership(t *testing.T) {
	e := newEnv(t)
	u := e.create(t, newDomain(t, e.pool))
	_, err := e.store.Update(e.admin, u.ID, user.UpdateInput{EmailOwnershipVerified: patch.Null[bool]()})
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Kind != errcode.InvalidInput {
		t.Fatalf("err = %v, want invalid input", err)
	}
}

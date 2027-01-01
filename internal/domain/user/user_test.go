package user_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/user"
)

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
}

func TestCheckUpdatable(t *testing.T) {
	if err := user.CheckUpdatable(lifecycle.StateReady, lifecycle.NoRequest); err != nil {
		t.Fatal(err)
	}
	wantCode(t, user.CheckUpdatable(lifecycle.StateDeleted, lifecycle.NoRequest), "user_update_conflict")
	wantCode(t, user.CheckUpdatable(lifecycle.StateReady, lifecycle.DesiredPurged), "user_update_conflict")
}

func TestCheckRoleChange(t *testing.T) {
	give := user.UpdateInput{Role: patch.Set(user.RoleSuperadmin)}
	if err := user.CheckRoleChange(true, user.RoleUser, give); err != nil {
		t.Fatal(err)
	}
	wantCode(t, user.CheckRoleChange(false, user.RoleUser, give), "user_update_forbidden")
	wantCode(t, user.CheckRoleChange(false, user.RoleMonitor, user.UpdateInput{}), "user_update_forbidden")
	if err := user.CheckRoleChange(false, user.RoleUser, user.UpdateInput{Role: patch.Set(user.RoleUser)}); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyASuperadminSetsAPolicy(t *testing.T) {
	if err := user.CheckPolicyAccess(errcode.Update, rbac.Superadmin, true); err != nil {
		t.Fatal(err)
	}
	wantCode(t, user.CheckPolicyAccess(errcode.Update, rbac.User, true), "user_update_forbidden")
}

func TestSetsPolicy(t *testing.T) {
	if (user.UpdateInput{}).SetsPolicy() {
		t.Fatal("an empty update sets no policy")
	}
	if !(user.UpdateInput{ContainerUID: patch.Set(int32(1))}).SetsPolicy() {
		t.Fatal("the container uid is a superadmin value")
	}
}

func TestCreateWithoutAPasswordIsValid(t *testing.T) {
	in := user.CreateInput{Email: "a@example.com", Username: "a", Role: ptr(user.RoleUser)}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	in.NeedPasswordChg = ptr(true)
	wantCode(t, in.Validate(), "user_create_bad-request")
}

// The role admin is deprecated: a create and an update with it are invalid input.
func TestTheRoleAdminIsInvalid(t *testing.T) {
	admin := user.Role("admin")
	if admin.Valid() {
		t.Fatal("admin is a valid role")
	}
	wantCode(t, user.CreateInput{Email: "a@example.com", Username: "a", Role: &admin}.Validate(), "user_create_bad-request")
	wantCode(t, user.UpdateInput{Role: patch.Set(admin)}.Validate(), "user_update_bad-request")
}

func TestInt32RejectsAValueOutOfRange(t *testing.T) {
	if n, err := user.Int32(errcode.Create, "containerUid", 1000); err != nil || n != 1000 {
		t.Fatalf("Int32(1000) = %d, %v", n, err)
	}
	_, err := user.Int32(errcode.Create, "containerUid", 4294967297)
	wantCode(t, err, "user_create_bad-request")
	_, err = user.Int32(errcode.Update, "containerMainGid", -2147483649)
	wantCode(t, err, "user_update_bad-request")
}

func TestCreateTakesAtMostMaxBulkItemsProjectIDs(t *testing.T) {
	in := user.CreateInput{Email: "a@example.com", Username: "a", Role: ptr(user.RoleUser)}
	for range user.MaxBulkItems {
		in.ProjectIDs = append(in.ProjectIDs, entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())))
	}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	in.ProjectIDs = append(in.ProjectIDs, entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())))
	wantCode(t, in.Validate(), "user_create_bad-request")
}

func TestCreateInputTakesTheDefaultsForTheValuesLeftNil(t *testing.T) {
	got := user.CreateInput{}.WithDefaults()
	if *got.Role != user.RoleUser || !*got.IsActive || !*got.EmailVerified || *got.NeedPasswordChg {
		t.Errorf("defaults = %v %v %v %v, want user, active, verified, no password change", *got.Role, *got.IsActive, *got.EmailVerified, *got.NeedPasswordChg)
	}
	set := user.CreateInput{Role: ptr(user.RoleMonitor), IsActive: ptr(false), EmailVerified: ptr(false), NeedPasswordChg: ptr(true)}.WithDefaults()
	if *set.Role != user.RoleMonitor || *set.IsActive || *set.EmailVerified || !*set.NeedPasswordChg {
		t.Errorf("a set value changed: %v %v %v %v", *set.Role, *set.IsActive, *set.EmailVerified, *set.NeedPasswordChg)
	}
}

func ptr[T any](v T) *T { return &v }

func TestEmailOwnershipAfter(t *testing.T) {
	cur := user.User{Email: "a@example.com"}
	ptr := func(b bool) *bool { return &b }
	for name, tc := range map[string]struct {
		role rbac.SystemRole
		in   user.UpdateInput
		want *bool
	}{
		"email left out":                     {rbac.User, user.UpdateInput{}, nil},
		"same email":                         {rbac.User, user.UpdateInput{Email: patch.Set("a@example.com")}, nil},
		"letter case only by a superadmin":   {rbac.Superadmin, user.UpdateInput{Email: patch.Set("A@Example.com")}, nil},
		"letter case only by another admin":  {rbac.User, user.UpdateInput{Email: patch.Set("A@Example.com")}, nil},
		"new email by a superadmin":          {rbac.Superadmin, user.UpdateInput{Email: patch.Set("b@example.com")}, ptr(true)},
		"new email by another administrator": {rbac.User, user.UpdateInput{Email: patch.Set("b@example.com")}, ptr(false)},
		"input wins over the rule":           {rbac.Superadmin, user.UpdateInput{Email: patch.Set("b@example.com"), EmailOwnershipVerified: patch.Set(false)}, ptr(false)},
	} {
		got := user.EmailOwnershipAfter(tc.role, cur, tc.in)
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}

func TestCheckOwnershipAccess(t *testing.T) {
	if err := user.CheckOwnershipAccess(errcode.Create, rbac.Superadmin, true); err != nil {
		t.Fatal(err)
	}
	if err := user.CheckOwnershipAccess(errcode.Create, rbac.User, false); err != nil {
		t.Fatal(err)
	}
	wantCode(t, user.CheckOwnershipAccess(errcode.Create, rbac.User, true), "user_create_forbidden")
}

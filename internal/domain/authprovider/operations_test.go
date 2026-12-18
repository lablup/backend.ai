package authprovider_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func TestEveryOperationNamesTheAuthProviderTypeAndAUniqueAction(t *testing.T) {
	ops := []rbac.Operation{
		authprovider.CreateOperation().Operation, authprovider.GetOperation().Operation,
		authprovider.BulkGetOperation().Operation, authprovider.SearchOperation().Operation,
		authprovider.UpdateOperation().Operation, authprovider.TestOperation().Operation,
		authprovider.PartialBulkUpdateOperation().Operation, authprovider.PurgeOperation().Operation,
		authprovider.PartialBulkPurgeOperation().Operation,
	}
	seen := map[string]bool{}
	for _, op := range ops {
		if op.EntityType != "auth_provider" {
			t.Errorf("%s names the entity type %q", op.ActionName, op.EntityType)
		}
		if seen[op.ActionName] {
			t.Errorf("the action name %q is used twice", op.ActionName)
		}
		seen[op.ActionName] = true
	}
}

func TestTheBuiltinPasswordInstanceIsProtected(t *testing.T) {
	if err := authprovider.CheckCreate("password", "ldap"); err == nil {
		t.Error("a create with the reserved slug is allowed")
	}
	if err := authprovider.CheckCreate("corp", "ldap"); err != nil {
		t.Errorf("a create with another slug is refused: %v", err)
	}
	if err := authprovider.CheckCreate("corp", "password"); err == nil {
		t.Error("a create of the kind password is allowed")
	}
	if err := authprovider.CheckPurge("password"); err == nil {
		t.Error("the purge of the built-in instance is allowed")
	}
	if err := authprovider.CheckPurge("corp"); err != nil {
		t.Errorf("the purge of another instance is refused: %v", err)
	}
	name, off := "Password", false
	if err := authprovider.CheckBuiltinUpdate("password", authprovider.UpdateInput{Name: &name, Enabled: &off}); err != nil {
		t.Errorf("a rename and a disable of the built-in instance are refused: %v", err)
	}
	role := "admin"
	for _, in := range []authprovider.UpdateInput{
		{RoleCap: &role}, {Settings: []byte(`{}`)}, {Secret: []byte(`{}`)}, {GroupClaim: patch.Null[string]()},
	} {
		if err := authprovider.CheckBuiltinUpdate("password", in); err == nil {
			t.Errorf("update %+v of the built-in instance is allowed", in)
		}
		if err := authprovider.CheckBuiltinUpdate("corp", in); err != nil {
			t.Errorf("update %+v of another instance is refused: %v", in, err)
		}
	}
}

func TestTheCreatedRoleIsNotAboveTheCap(t *testing.T) {
	for _, tc := range []struct {
		provisioning, role, roleCap string
		ok                          bool
	}{
		{"deny", "", "user", true}, {"reauth_link", "", "admin", true},
		{"create", "user", "user", true}, {"create", "user", "admin", true}, {"create", "admin", "admin", true},
		{"create", "", "user", false}, {"create", "admin", "user", false},
		{"deny", "admin", "user", false}, {"create", "monitor", "admin", false},
		{"create", "superadmin", "admin", false}, {"create", "user", "monitor", false},
	} {
		if err := authprovider.CheckTemplate(errcode.Create, tc.provisioning, tc.role, tc.roleCap); (err == nil) != tc.ok {
			t.Errorf("CheckTemplate(%s, %q, %s) = %v, want ok %v", tc.provisioning, tc.role, tc.roleCap, err, tc.ok)
		}
	}
}

func TestACreateTemplateWithNoRoleIsBadRequestForTheOperation(t *testing.T) {
	for _, op := range []errcode.Operation{errcode.Create, errcode.Update} {
		err := authprovider.CheckTemplate(op, "create", "", "user")
		var ec *errcode.Error
		if !errors.As(err, &ec) || ec.Kind != errcode.InvalidInput || ec.Operation != op {
			t.Errorf("operation %s: err = %v, want invalid input of that operation", op, err)
		}
	}
}

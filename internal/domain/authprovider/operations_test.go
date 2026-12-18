package authprovider_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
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
	if err := authprovider.CheckKindChange("password", "ldap"); err == nil {
		t.Error("a kind change of the built-in instance is allowed")
	}
	if err := authprovider.CheckKindChange("password", "password"); err != nil {
		t.Errorf("the same kind is refused: %v", err)
	}
}

func TestTheCreatedRoleIsNotAboveTheCap(t *testing.T) {
	for _, tc := range []struct {
		role, roleCap string
		ok            bool
	}{
		{"", "user", true}, {"", "admin", true}, {"user", "user", true}, {"user", "admin", true}, {"admin", "admin", true},
		{"admin", "user", false}, {"monitor", "admin", false}, {"admin", "monitor", false},
		{"superadmin", "admin", false}, {"user", "superadmin", false},
	} {
		if err := authprovider.CheckTemplate(tc.role, tc.roleCap); (err == nil) != tc.ok {
			t.Errorf("CheckTemplate(%s, %s) = %v, want ok %v", tc.role, tc.roleCap, err, tc.ok)
		}
	}
}

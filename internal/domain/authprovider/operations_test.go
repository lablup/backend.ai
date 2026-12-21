package authprovider_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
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
	name, off, provisioning := "Password", false, "create"
	if err := authprovider.CheckBuiltinUpdate("password", authprovider.UpdateInput{Name: &name, Enabled: &off}); err != nil {
		t.Errorf("a rename and a disable of the built-in instance are refused: %v", err)
	}
	for _, in := range []authprovider.UpdateInput{
		{Provisioning: &provisioning}, {Settings: []byte(`{}`)}, {Secret: []byte(`{}`)}, {GroupClaim: patch.Null[string]()},
	} {
		if err := authprovider.CheckBuiltinUpdate("password", in); err == nil {
			t.Errorf("update %+v of the built-in instance is allowed", in)
		}
		if err := authprovider.CheckBuiltinUpdate("corp", in); err != nil {
			t.Errorf("update %+v of another instance is refused: %v", in, err)
		}
	}
}

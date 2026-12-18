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

package executionenvironment

import (
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_execution_environment", errcode.Create)}
}

// GetOperation is the get of one execution environment.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_execution_environment", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_execution_environments", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_execution_environments", errcode.Search)}
}

// UpdateOperation is the update of one execution environment.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_execution_environment", errcode.Update)}
}

// PurgeOperation is the purge of one execution environment.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_execution_environment", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update the standard operations require.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_execution_environments", errcode.Update)}
}

// ReadCredentialOperation is the READ of the credential a write names.
func ReadCredentialOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.CredentialKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "read_credential_of_execution_environment", CodeOperation: errcode.Read,
	}}
}

// PurgeSelected is the conflict of a purge of an environment a resource group still has.
func PurgeSelected() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("a resource group still has the execution environment: set executionEnvironmentId of the group to null first")
}

// NodeLabelKeySelected is the conflict of a change of the node label key of an environment
// whose values resource groups select.
func NodeLabelKeySelected() error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).
		WithMsg("resource groups select values of the node label key: take the execution environment from them first")
}

// PurgeBlocked is the conflict of a purge of an environment that agents still name.
func PurgeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("an agent that the execution environment reported still exists")
}

// CredentialNotToken is the invalid input of a credential that is not a token.
func CredentialNotToken(op errcode.Operation, kind string) error {
	return invalid(op, fmt.Sprintf("the credential has the kind %q, not %q", kind, CredentialKindToken))
}

// PartialBulkPurgeOperation is the partial bulk purge the standard operations require.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_execution_environments", errcode.Purge)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each environment once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ExecutionEnvironmentID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no execution environment is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d execution environments are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ExecutionEnvironmentID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("execution environment %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

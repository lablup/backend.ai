package artifactregistry

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of an artifact registry the gate decides and the audit record names.

// CreateOperation is the create.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_artifact_registry", errcode.Create)}
}

// GetOperation is the get of one registry.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_artifact_registry", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_artifact_registries", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_artifact_registries", errcode.Search)}
}

// SearchReadableOperation is the search of the registries the caller may read, decided on each
// registry as the partial bulk get is.
func SearchReadableOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "search_readable_artifact_registries", errcode.Search)}
}

// AggregateOperation is the global aggregate, decided as the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_artifact_registries", errcode.Search)}
}

// UpdateOperation is the update of one registry.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_artifact_registry", errcode.Update)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_artifact_registries", errcode.Update)}
}

// PurgeOperation is the purge of one registry.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_artifact_registry", errcode.Purge)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_artifact_registries", errcode.Purge)}
}

// ScanOperation is the request of a scan: the update of the registry.
func ScanOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "scan_artifact_registry", errcode.Update)}
}

// ImportModelOperation is the request of the import of one model: the READ of the registry,
// not the UPDATE of a scan. The artifact is made by the worker.
func ImportModelOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "import_artifact_model", errcode.Update)}
}

// UpdateVFolderOperation is the UPDATE of the vfolder a model import names: the files go into it.
func UpdateVFolderOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.VFolderKind{}.Type(), Permission: rbac.PermissionUpdate,
		ActionName: "import_model_into_vfolder", CodeOperation: errcode.Update,
	}}
}

// ListScansOperation is the list of the scans under several registries: the READ of each.
func ListScansOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_artifact_registry_scans", errcode.Search)}
}

// ReadScanOperation is the read of scans by id: the READ of the registry that owns each.
func ReadScanOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_artifact_registry_scan", errcode.Read)}
}

// BulkReadScanOperation is ReadScanOperation for several scans.
func BulkReadScanOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_artifact_registry_scans", errcode.Read)}
}

// ReadCredentialOperation is the READ of the credential a write names.
func ReadCredentialOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: entity.CredentialKind{}.Type(), Permission: rbac.PermissionRead,
		ActionName: "read_credential_of_artifact_registry", CodeOperation: errcode.Read,
	}}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}

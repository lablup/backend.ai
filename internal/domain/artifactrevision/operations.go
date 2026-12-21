package artifactrevision

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of an artifact revision. The permission is the one of the artifact that
// owns the revision, so each operation names the artifact type.

// ReadOperation is the read of revisions by id: the READ of the artifact of each.
func ReadOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_artifact_revision", errcode.Read)}
}

// BulkReadOperation is ReadOperation for several revisions.
func BulkReadOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_artifact_revisions", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_artifact_revisions", errcode.Search)}
}

// ListOperation is the list of the revisions under several artifacts. The permission is
// asked of each artifact.
func ListOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_artifact_revisions", errcode.Search)}
}

// ImportOperation is the import request of one revision: the UPDATE of the artifact.
func ImportOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "import_artifact_revision", errcode.Update)}
}

// PartialBulkImportOperation is the partial bulk import.
func PartialBulkImportOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_import_artifact_revisions", errcode.Update)}
}

// CancelOperation is the cancel of an import.
func CancelOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "cancel_artifact_revision_import", errcode.Update)}
}

// CleanupOperation is the cleanup request of one revision.
func CleanupOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "cleanup_artifact_revision", errcode.Update)}
}

// PartialBulkCleanupOperation is the partial bulk cleanup.
func PartialBulkCleanupOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_cleanup_artifact_revisions", errcode.Update)}
}

// ApproveOperation is the approval of one revision.
func ApproveOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "approve_artifact_revision", errcode.Update)}
}

// RejectOperation is the rejection of one revision.
func RejectOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "reject_artifact_revision", errcode.Update)}
}

// ReadCredentialOperation is the READ of the credential an import names: the Storage Proxy
// pulls with it.
func ReadCredentialOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType:    entity.CredentialKind{}.Type(),
		Permission:    rbac.PermissionRead,
		ActionName:    "read_credential_of_artifact_import",
		CodeOperation: errcode.Read,
	}}
}

// UpdateVFolderOperation is the UPDATE of the vfolder an import names: the files go into it.
func UpdateVFolderOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType:    entity.VFolderKind{}.Type(),
		Permission:    rbac.PermissionUpdate,
		ActionName:    "import_into_vfolder",
		CodeOperation: errcode.Update,
	}}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: OwnerType(), Permission: p, ActionName: action, CodeOperation: code}
}

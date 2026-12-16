package runtimevariant

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// VariantCreateOperation is the create of a runtime variant.
func VariantCreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: variantOperation(rbac.PermissionCreate, "create_runtime_variant", errcode.Create)}
}

// VariantGetOperation is the get of one runtime variant.
func VariantGetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: variantOperation(rbac.PermissionRead, "get_runtime_variant", errcode.Read)}
}

// VariantBulkGetOperation is the bulk get of the `nodes` read.
func VariantBulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: variantOperation(rbac.PermissionRead, "bulk_get_runtime_variants", errcode.Read)}
}

// VariantSearchOperation is the global search of the runtime variants.
func VariantSearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: variantOperation(rbac.PermissionRead, "search_runtime_variants", errcode.Search)}
}

// VariantPublicSearchOperation is the search of the runtime variants in the public scope.
func VariantPublicSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: variantOperation(rbac.PermissionRead, "public_search_runtime_variants", errcode.Search)}
}

// VariantUpdateOperation is the update of one runtime variant.
func VariantUpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: variantOperation(rbac.PermissionUpdate, "update_runtime_variant", errcode.Update)}
}

// VariantPurgeOperation is the purge of one runtime variant.
func VariantPurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: variantOperation(rbac.PermissionHardDelete, "purge_runtime_variant", errcode.Purge)}
}

// VariantPartialBulkUpdateOperation is the partial bulk update of the runtime variants.
func VariantPartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: variantOperation(rbac.PermissionUpdate, "partial_bulk_update_runtime_variants", errcode.Update)}
}

// VariantPartialBulkPurgeOperation is the partial bulk purge of the runtime variants.
func VariantPartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: variantOperation(rbac.PermissionHardDelete, "partial_bulk_purge_runtime_variants", errcode.Purge)}
}

func variantOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: VariantType(), Permission: p, ActionName: action, CodeOperation: code}
}

// PresetCreateOperation is the create of a runtime variant preset.
func PresetCreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: presetOperation(rbac.PermissionCreate, "create_runtime_variant_preset", errcode.Create)}
}

// PresetGetOperation is the get of one runtime variant preset.
func PresetGetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: presetOperation(rbac.PermissionRead, "get_runtime_variant_preset", errcode.Read)}
}

// PresetBulkGetOperation is the bulk get of the `nodes` read.
func PresetBulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: presetOperation(rbac.PermissionRead, "bulk_get_runtime_variant_presets", errcode.Read)}
}

// PresetSearchOperation is the global search of the runtime variant presets.
func PresetSearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: presetOperation(rbac.PermissionRead, "search_runtime_variant_presets", errcode.Search)}
}

// PresetPublicSearchOperation is the search of the runtime variant presets in the public scope.
func PresetPublicSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: presetOperation(rbac.PermissionRead, "public_search_runtime_variant_presets", errcode.Search)}
}

// PresetUpdateOperation is the update of one runtime variant preset.
func PresetUpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: presetOperation(rbac.PermissionUpdate, "update_runtime_variant_preset", errcode.Update)}
}

// PresetPurgeOperation is the purge of one runtime variant preset.
func PresetPurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: presetOperation(rbac.PermissionHardDelete, "purge_runtime_variant_preset", errcode.Purge)}
}

// PresetPartialBulkUpdateOperation is the partial bulk update of the runtime variant presets.
func PresetPartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: presetOperation(rbac.PermissionUpdate, "partial_bulk_update_runtime_variant_presets", errcode.Update)}
}

// PresetPartialBulkPurgeOperation is the partial bulk purge of the runtime variant presets.
func PresetPartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: presetOperation(rbac.PermissionHardDelete, "partial_bulk_purge_runtime_variant_presets", errcode.Purge)}
}

func presetOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: PresetType(), Permission: p, ActionName: action, CodeOperation: code}
}

// PresetListByVariantOperation is the list of the presets under several runtime variants. The
// permission is asked of each runtime variant and of each preset.
func PresetListByVariantOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType:    entity.RuntimeVariantKind{}.Type(),
		Permission:    rbac.PermissionRead,
		ActionName:    "list_runtime_variant_presets_of_variants",
		CodeOperation: errcode.Search,
	}}
}

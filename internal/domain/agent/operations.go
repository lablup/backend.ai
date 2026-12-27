package agent

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of an agent the gate decides and the audit record names.

// GetOperation is the get of one agent.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_agent", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_agents", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_agents", errcode.Search)}
}

// ScopedSearchOperation is the search within resource groups: the bit for the agent type in
// each group.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_agents", errcode.Search)}
}

// GroupListOperation is the list of the agents under each of several resource groups, each
// decided on its own.
func GroupListOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "list_resource_group_agents", errcode.Search)}
}

// AggregateOperation is the global aggregate. Its gate is that of the search.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "aggregate_agents", errcode.Search)}
}

// UpdateOperation is the update of one agent.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_agent", errcode.Update)}
}

// MoveOperation is the move to another resource group: the UPDATE of the agent.
func MoveOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "move_agent", errcode.Update)}
}

// MoveInGroupOperation is the CREATE of the agent in the new resource group.
func MoveInGroupOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "move_agent_into_group", errcode.Update)}
}

// PurgeOperation is the purge of one agent.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_agent", errcode.Purge)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_agents", errcode.Update)}
}

// PartialBulkPurgeOperation is the partial bulk purge.
func PartialBulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_purge_agents", errcode.Purge)}
}

// InstalledImagesOperation is the read of the images of an agent: the READ of the agent. The
// images themselves are read through the image Ops, which apply the gate of the image read.
func InstalledImagesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_agent_installed_images", errcode.Search)}
}

// PurgeImagesOperation is the request to delete images from the disk of an agent. It is decided
// on the agent entity type as a whole, so a superadmin passes it.
func PurgeImagesOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionUpdate, "purge_agent_images", errcode.Update)}
}

// SearchSessionsOperation is the search of the sessions that have kernels on an agent: the READ
// of the sessions in the scope of the agent.
func SearchSessionsOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: rbac.Operation{
		EntityType: entity.SessionKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "search_sessions_of_agent", CodeOperation: errcode.Search,
	}}
}

// RelatedSessionsOperation is the READ of the sessions that the sessions and kernels filter of a
// scoped agent search reads.
func RelatedSessionsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: rbac.Operation{
		EntityType: entity.SessionKind{}.Type(), Permission: rbac.PermissionRead, ActionName: "filter_agents_by_sessions", CodeOperation: errcode.Search,
	}}
}

// KernelDeviceAgentsOperation is the READ of the agents of the GPUs kernels got: without it the
// identity and the location of a device are left out.
func KernelDeviceAgentsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "read_kernel_device_agents", errcode.Read)}
}

// BulkGetNodeDevicesOperation is the partial bulk get of devices of nodes by their own id,
// under the READ of the agent of each.
func BulkGetNodeDevicesOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_agent_devices", errcode.Read)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}

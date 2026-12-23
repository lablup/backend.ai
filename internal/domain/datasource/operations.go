package datasource

import (
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a data source. A data source has no permission type and no graph node, so
// only a superadmin passes a write, and a superadmin and a monitor a read.

// CreateOperation is the create of a data source.
func CreateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionCreate, "create_data_source", errcode.Create)}
}

// GetOperation is the get of one data source.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_data_source", errcode.Read)}
}

// BulkGetOperation is the bulk get of the `nodes` read.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_data_sources", errcode.Read)}
}

// SearchOperation is the global search.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_data_sources", errcode.Search)}
}

// PublicSearchOperation is the search of every signed-in user.
func PublicSearchOperation() rbac.Operation {
	return operation(rbac.PermissionRead, "public_search_data_sources", errcode.Search)
}

// UpdateOperation is the update of one data source.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_data_source", errcode.Update)}
}

// PurgeOperation is the purge of one data source.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "purge_data_source", errcode.Purge)}
}

// LinkOperation links an agent to a data source.
func LinkOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionUpdate, "link_data_source_agent", errcode.Update)}
}

// UnlinkOperation removes a link.
func UnlinkOperation() rbac.RelationOp {
	return rbac.RelationOp{Operation: operation(rbac.PermissionUpdate, "unlink_data_source_agent", errcode.Update)}
}

// PartialBulkLinkOperation links several pairs.
func PartialBulkLinkOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "link_data_source_agents", errcode.Update)}
}

// PartialBulkUnlinkOperation removes several links.
func PartialBulkUnlinkOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "unlink_data_source_agents", errcode.Update)}
}

// SearchAgentsOperation is the global search of the links.
func SearchAgentsOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_data_source_agents", errcode.Search)}
}

// ListAgentsOperation reads the links under several data sources or several agents.
func ListAgentsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_data_source_agents", errcode.Search)}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}

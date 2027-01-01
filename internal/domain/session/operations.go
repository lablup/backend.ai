package session

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations of a session the gate decides and the audit record names.

// CreateOperation is the create of a session in a project. The gate asks the CREATE bit of
// the session in the scope of the project.
func CreateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "create_session", errcode.Create)}
}

// CreateIngressOperation is the CREATE of an ingress in the project of a session. It is needed
// too by a create that names a name or a port for an app, and, for an existing session, by the
// create of the ingress of an app and by a start of an app that makes one.
func CreateIngressOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: rbac.Operation{
		EntityType: ingress.Kind{}.Type(), Permission: rbac.PermissionCreate,
		ActionName: "create_session_ingress", CodeOperation: errcode.Create,
	}}
}

// ComputeScheduleOperation is the schedule computation of a session that would be created in a
// project: it needs the create permission there and writes nothing.
func ComputeScheduleOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionCreate, "compute_session_schedule", errcode.Read)}
}

// GetOperation is the get of one session.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_session", errcode.Read)}
}

// BulkGetOperation is the partial bulk get.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_sessions", errcode.Read)}
}

// BulkGetKernelsOperation is the partial bulk get of kernels by id. A kernel is read under the
// READ of its session.
func BulkGetKernelsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_kernels", errcode.Read)}
}

// BulkGetKernelGroupsOperation is the partial bulk get of kernel groups by id. A kernel group
// is read under the READ of its session.
func BulkGetKernelGroupsOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "bulk_get_kernel_groups", errcode.Read)}
}

// SearchOperation is the search of every session.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "search_sessions", errcode.Search)}
}

// ScopedSearchOperation is the search of the sessions of scopes.
func ScopedSearchOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "scoped_search_sessions", errcode.Search)}
}

// UpdateOperation is the update of one session.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "update_session", errcode.Update)}
}

// PartialBulkUpdateOperation is the partial bulk update.
func PartialBulkUpdateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionUpdate, "partial_bulk_update_sessions", errcode.Update)}
}

// StopOperation is the stop request of one session.
func StopOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "stop_session", errcode.Update)}
}

// StartOperation is the start request of one stopped session.
func StartOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "start_session", errcode.Update)}
}

// StartAppOperation is the request to start an app of a session.
func StartAppOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "start_session_app", errcode.Update)}
}

// StopAppOperation is the request to stop an app of a session.
func StopAppOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "stop_session_app", errcode.Update)}
}

// ListAppRequestsOperation is the search of the requests of the apps of a session, under the
// session as a scope.
func ListAppRequestsOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: operation(rbac.PermissionRead, "search_session_app_requests", errcode.Search)}
}

// GetAppRequestOperation is the get of one request of an app, under the READ of its session.
func GetAppRequestOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_session_app_request", errcode.Read)}
}

// TerminateOperation is the terminate request of one session. It needs the permission of the
// purge.
func TerminateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionHardDelete, "terminate_session", errcode.Purge)}
}

// PartialBulkTerminateOperation is the partial bulk terminate request.
func PartialBulkTerminateOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionHardDelete, "partial_bulk_terminate_sessions", errcode.Purge)}
}

// ReferenceUpdateOperation is the UPDATE of a virtual folder a session create mounts read
// write, beside its READ.
func ReferenceUpdateOperation(t entity.Type) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: t, Permission: rbac.PermissionUpdate, ActionName: "update_" + string(t) + "_for_session_create", CodeOperation: errcode.Create,
	}}
}

// ReferenceReadOperation is the read of an entity a session create refers to (an image, a
// virtual folder, a network, a session group or a session it depends on). The acting user needs
// the READ of it.
func ReferenceReadOperation(t entity.Type) rbac.SingleOp {
	return rbac.SingleOp{Operation: rbac.Operation{
		EntityType: t, Permission: rbac.PermissionRead, ActionName: "read_" + string(t) + "_for_session_create", CodeOperation: errcode.Create,
	}}
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: Type(), Permission: p, ActionName: action, CodeOperation: code}
}

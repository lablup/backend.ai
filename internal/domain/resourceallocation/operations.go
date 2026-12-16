package resourceallocation

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// The operations the gate decides and the audit record names. A resource allocation is a field
// of the session, so each one asks the READ of the sessions.

func sessionRead(action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.SessionKind{}.Type(), Permission: rbac.PermissionRead, ActionName: action, CodeOperation: code}
}

func projectRead(action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.ProjectKind{}.Type(), Permission: rbac.PermissionRead, ActionName: action, CodeOperation: code}
}

// SearchOperation is the search of every resource allocation: the global READ of the sessions.
func SearchOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: sessionRead("search_resource_allocations", errcode.Search)}
}

// ScopedSearchOperation is the search within sessions: the READ of each session.
func ScopedSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: sessionRead("scoped_search_resource_allocations", errcode.Search)}
}

// SearchOfSessionOperation is the search of the resource allocations of the current kernels of
// one session: the READ of the session.
func SearchOfSessionOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: sessionRead("search_resource_allocations_of_session", errcode.Search)}
}

// SearchOfKernelOperation is the search of the resource allocations of one kernel: the READ of
// the session of the kernel.
func SearchOfKernelOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: sessionRead("search_resource_allocations_of_kernel", errcode.Search)}
}

// AggregateOperation is the aggregate of every resource allocation: the global READ of the
// sessions.
func AggregateOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: sessionRead("aggregate_resource_allocations", errcode.Search)}
}

// ScopedAggregateSessionOperation is the aggregate within a session: the READ of the session.
func ScopedAggregateSessionOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: sessionRead("scoped_aggregate_resource_allocations", errcode.Search)}
}

// ScopedAggregateOperation is the aggregate within a user, a project or a domain: the READ of
// the sessions in the scope.
func ScopedAggregateOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: sessionRead("scoped_aggregate_resource_allocations", errcode.Search)}
}

// EffectiveLimitsOperation is the read of the limits of the acting user in a project: the READ
// of the project.
func EffectiveLimitsOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: projectRead("get_effective_resource_limits", errcode.Read)}
}

// AdminEffectiveLimitsOperation is the read of the limits of any user: a superadmin only.
func AdminEffectiveLimitsOperation() rbac.SuperadminOp {
	return rbac.SuperadminOp{Operation: projectRead("get_admin_effective_resource_limits", errcode.Read)}
}

// PresetAvailabilitiesOperation is the read of the availability of the presets in a project: the
// READ of the project.
func PresetAvailabilitiesOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: projectRead("get_resource_preset_availabilities", errcode.Read)}
}

package resourcegroup

import (
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// MaxAssignments is the number of assignments one replace takes at most.
const MaxAssignments = 100

// Assignment is the resource policy and the session profile of one scope (a domain, a project
// or a user) in one resource group. The relation that lets the scope use the group is another
// row: an assignment does not make the group usable.
type Assignment[K ScopeKind] struct {
	ScopeID          entity.ID[K]
	ResourceGroupID  entity.ResourceGroupID
	ResourcePolicyID *entity.ResourcePolicyID
	SessionProfileID *entity.SessionProfileID
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// The assignments of a domain, a project and a user.
type (
	// DomainAssignment is the assignment of a domain.
	DomainAssignment = Assignment[entity.DomainKind]
	// ProjectAssignment is the assignment of a project.
	ProjectAssignment = Assignment[entity.ProjectKind]
	// UserAssignment is the assignment of a user.
	UserAssignment = Assignment[entity.UserKind]
)

// AssignmentItem is the assignment of one resource group in a replace. At least one of the
// policy and the profile is set.
type AssignmentItem struct {
	ResourceGroupID  entity.ResourceGroupID
	ResourcePolicyID *entity.ResourcePolicyID
	SessionProfileID *entity.SessionProfileID
}

// ReplaceAssignmentsInput replaces every assignment of one scope with Items.
type ReplaceAssignmentsInput[K ScopeKind] struct {
	ScopeID entity.ID[K]
	Items   []AssignmentItem
}

// Validate checks the input: at most MaxAssignments items, a resource group once, and a policy
// or a profile in each item.
func (in ReplaceAssignmentsInput[K]) Validate() error {
	if len(in.Items) > MaxAssignments {
		return invalid(errcode.Update, fmt.Sprintf("%d assignments, over the limit %d", len(in.Items), MaxAssignments))
	}
	seen := make(map[entity.ResourceGroupID]struct{}, len(in.Items))
	for _, it := range in.Items {
		if it.ResourcePolicyID == nil && it.SessionProfileID == nil {
			return invalid(errcode.Update, fmt.Sprintf("the assignment of resource group %s has neither a resource policy nor a session profile", it.ResourceGroupID))
		}
		if _, ok := seen[it.ResourceGroupID]; ok {
			return invalid(errcode.Update, fmt.Sprintf("resource group %s is named twice", it.ResourceGroupID))
		}
		seen[it.ResourceGroupID] = struct{}{}
	}
	return nil
}

// ReplaceAssignmentsOperation is the replace of the assignments of one scope. It is decided
// outside the permission graph, on the resource policy type.
func ReplaceAssignmentsOperation[K ScopeKind]() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: rbac.Operation{
		EntityType:    entity.ResourcePolicyKind{}.Type(),
		Permission:    rbac.PermissionUpdate,
		ActionName:    "replace_" + string(ScopeType[K]()) + "_resource_group_assignments",
		CodeOperation: errcode.Update,
	}}
}

// AssignmentNotFound is the miss of the scope, a resource group, a resource policy or a session
// profile of a replace. The error names the entity type of what is missing.
func AssignmentNotFound(t entity.Type, id fmt.Stringer) error {
	return errcode.NewEntity(t, errcode.Update, errcode.NotFound).WithMsg(fmt.Sprintf("%s %s does not exist", t, id))
}

// SetsSessionProfile reports whether an item names a session profile.
func (in ReplaceAssignmentsInput[K]) SetsSessionProfile() bool {
	for _, it := range in.Items {
		if it.SessionProfileID != nil {
			return true
		}
	}
	return false
}

// ReplaceSessionProfileOperation is the superadmin gate of a replace that names a session
// profile.
func ReplaceSessionProfileOperation[K ScopeKind]() rbac.SuperadminOp {
	return rbac.SuperadminOp{Operation: rbac.Operation{
		EntityType:    entity.SessionProfileKind{}.Type(),
		Permission:    rbac.PermissionUpdate,
		ActionName:    "replace_" + string(ScopeType[K]()) + "_resource_group_assignments_with_session_profile",
		CodeOperation: errcode.Update,
	}}
}

// UserAssignmentList is the assignments of one user, by resource group.
type UserAssignmentList struct {
	UserID entity.UserID
	Items  []UserAssignment
}

// ProjectAssignmentList is the assignments of one project, by resource group.
type ProjectAssignmentList struct {
	ProjectID entity.ProjectID
	Items     []ProjectAssignment
}

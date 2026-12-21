package resourceallocation

import (
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Limit is the limit of one resource slot. A nil Quantity is no limit; otherwise it is a
// decimal text.
type Limit struct {
	SlotName string
	Quantity *string
}

// SlotQuantity is a quantity of one resource slot, a decimal text.
type SlotQuantity struct {
	SlotName string
	Quantity string
}

// ScopeUsage is the limits of one scope, the quantity its sessions occupy, and what is left.
// The sessions that count are the ones the scheduler counts against a policy: a session in a
// holding state (session.HoldingStates) with the requested quantity of its current kernels.
type ScopeUsage struct {
	Limits     []Limit
	Used       []SlotQuantity
	Assignable []Limit
}

// GroupUsage is the capacity of the agents of a resource group that run sessions, what they
// hold, what is free, and the largest free quantity of one agent for each slot.
type GroupUsage struct {
	Capacity   []SlotQuantity
	Used       []SlotQuantity
	Free       []SlotQuantity
	MaxPerNode []SlotQuantity
}

// EffectiveLimits is what a user can assign in a project and a resource group: the smallest
// remaining quantity over the user, project and domain policies and their policies for the
// resource group, and what is free in the resource group. User, Project and Domain break it
// down by scope; each slot shows the policy with the least left. Project is nil unless the
// caller is a superadmin or may read the sessions of the project. A resource group that exists
// but is not usable for the project and the user gives the zero value: every list is empty and
// Project and ResourceGroup are nil.
type EffectiveLimits struct {
	Assignable    []Limit
	User          ScopeUsage
	Project       *ScopeUsage
	Domain        ScopeUsage
	ResourceGroup *GroupUsage
}

// LimitsInput is the input of the effective limits. A nil UserID is the acting user.
type LimitsInput struct {
	UserID          *entity.UserID
	ProjectID       entity.ProjectID
	ResourceGroupID entity.ResourceGroupID
}

// PresetAvailability is a resource preset and whether the effective limits allow it.
type PresetAvailability struct {
	ID              entity.ResourcePresetID
	Name            string
	ResourceSlots   []SlotQuantity
	SharedMemory    *int64
	ResourceGroupID *entity.ResourceGroupID
	Available       bool
}

// UsabilityFacts are the facts that make a resource group usable by a user in a project.
type UsabilityFacts struct {
	GroupExists       bool
	GroupActive       bool
	AssignedToProject bool
	AssignedToDomain  bool
	ProjectMember     bool
	UserExists        bool
}

// CheckUsable reports whether the resource group is usable: it is active, is assigned to both
// the project and its domain, and the user is a member of the project. A resource group or a
// user that does not exist is not found; one that exists and cannot be used is not usable.
func CheckUsable(f UsabilityFacts) (bool, error) {
	if !f.GroupExists || !f.UserExists {
		return false, errcode.NewEntity(Type(), errcode.Read, errcode.NotFound).WithMsg("the resource group or the user does not exist")
	}
	return f.GroupActive && f.AssignedToProject && f.AssignedToDomain && f.ProjectMember, nil
}

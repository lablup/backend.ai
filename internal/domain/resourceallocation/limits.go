package resourceallocation

import "github.com/lablup/backend.ai/internal/domain/entity"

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

// EffectiveLimits is what a user can assign in a project and a resource group: the minimum over
// the scopes, and the breakdown. Project is nil when the project is not shown and ResourceGroup
// when the agents are not shown.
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

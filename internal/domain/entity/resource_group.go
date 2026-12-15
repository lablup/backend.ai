package entity

// ResourceGroupKind is the entity kind of a resource group.
type ResourceGroupKind struct{}

// Type returns "resource_group".
func (ResourceGroupKind) Type() Type { return "resource_group" }

// ResourceGroupID identifies a resource group.
type ResourceGroupID = ID[ResourceGroupKind]

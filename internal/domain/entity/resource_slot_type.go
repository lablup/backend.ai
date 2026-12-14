package entity

// ResourceSlotTypeKind is the entity kind of a resource slot type.
type ResourceSlotTypeKind struct{}

// Type returns "resource_slot_type".
func (ResourceSlotTypeKind) Type() Type { return "resource_slot_type" }

// ResourceSlotTypeID identifies a resource slot type.
type ResourceSlotTypeID = ID[ResourceSlotTypeKind]

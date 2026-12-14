package entity

// ResourcePresetKind is the entity kind of a resource preset.
type ResourcePresetKind struct{}

// Type returns "resource_preset".
func (ResourcePresetKind) Type() Type { return "resource_preset" }

// ResourcePresetID identifies a resource preset.
type ResourcePresetID = ID[ResourcePresetKind]

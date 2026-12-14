package entity

// RolePresetKind is the entity kind of a role preset.
type RolePresetKind struct{}

// Type returns "role_preset".
func (RolePresetKind) Type() Type { return "role_preset" }

// RolePresetID identifies a role preset.
type RolePresetID = ID[RolePresetKind]

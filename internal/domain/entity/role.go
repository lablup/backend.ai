package entity

// RoleKind is the entity kind of a role.
type RoleKind struct{}

// Type returns "role".
func (RoleKind) Type() Type { return "role" }

// RoleID identifies a role.
type RoleID = ID[RoleKind]

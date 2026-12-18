package entity

// AuthProviderKind is the entity kind of a login method instance.
type AuthProviderKind struct{}

// Type returns "auth_provider".
func (AuthProviderKind) Type() Type { return "auth_provider" }

// AuthProviderID identifies a login method instance.
type AuthProviderID = ID[AuthProviderKind]

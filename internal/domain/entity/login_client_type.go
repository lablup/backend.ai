package entity

// LoginClientTypeKind is the entity kind of a login client type.
type LoginClientTypeKind struct{}

// Type returns "login_client_type".
func (LoginClientTypeKind) Type() Type { return "login_client_type" }

// LoginClientTypeID identifies a login client type.
type LoginClientTypeID = ID[LoginClientTypeKind]

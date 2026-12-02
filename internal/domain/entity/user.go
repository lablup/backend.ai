package entity

// UserKind is the entity kind of a user.
type UserKind struct{}

// Type returns "user".
func (UserKind) Type() Type { return "user" }

// UserID identifies a user.
type UserID = ID[UserKind]

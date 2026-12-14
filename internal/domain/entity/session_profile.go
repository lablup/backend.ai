package entity

// SessionProfileKind is the entity kind of a session profile.
type SessionProfileKind struct{}

// Type returns "session_profile".
func (SessionProfileKind) Type() Type { return "session_profile" }

// SessionProfileID identifies a session profile.
type SessionProfileID = ID[SessionProfileKind]

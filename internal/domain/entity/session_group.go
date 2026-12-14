package entity

// SessionGroupKind is the entity kind of a session group.
type SessionGroupKind struct{}

// Type returns "session_group".
func (SessionGroupKind) Type() Type { return "session_group" }

// SessionGroupID identifies a session group.
type SessionGroupID = ID[SessionGroupKind]

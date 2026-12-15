package entity

// SessionKind is the entity kind of a session.
type SessionKind struct{}

// Type returns "session".
func (SessionKind) Type() Type { return "session" }

// SessionID identifies a session.
type SessionID = ID[SessionKind]

package entity

// SystemSessionEnvironKind is the entity kind of a system session environ.
type SystemSessionEnvironKind struct{}

// Type returns "system_session_environ".
func (SystemSessionEnvironKind) Type() Type { return "system_session_environ" }

// SystemSessionEnvironID identifies a system session environ.
type SystemSessionEnvironID = ID[SystemSessionEnvironKind]

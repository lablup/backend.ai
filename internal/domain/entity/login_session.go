package entity

// LoginSessionKind is the field kind of a row of login_sessions. The owner of a row is the user
// who logged in.
type LoginSessionKind struct{}

// FieldType returns "login_session".
func (LoginSessionKind) FieldType() Type { return "login_session" }

// LoginSessionID identifies a row of login_sessions.
type LoginSessionID = FieldID[LoginSessionKind]

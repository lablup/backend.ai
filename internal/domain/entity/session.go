package entity

// SessionKind is the entity kind of a session.
type SessionKind struct{}

// Type returns "session".
func (SessionKind) Type() Type { return "session" }

// SessionID identifies a session.
type SessionID = ID[SessionKind]

// SessionRun is one run of a session. A restarted session has another main kernel.
type SessionRun struct {
	Session    SessionID
	MainKernel KernelID
}

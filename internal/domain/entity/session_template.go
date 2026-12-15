package entity

// SessionTemplateKind is the entity kind of a session template.
type SessionTemplateKind struct{}

// Type returns "session_template".
func (SessionTemplateKind) Type() Type { return "session_template" }

// SessionTemplateID identifies a session template.
type SessionTemplateID = ID[SessionTemplateKind]

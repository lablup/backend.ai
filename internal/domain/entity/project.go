package entity

// ProjectKind is the entity kind of a project.
type ProjectKind struct{}

// Type returns "project".
func (ProjectKind) Type() Type { return "project" }

// ProjectID identifies a project.
type ProjectID = ID[ProjectKind]

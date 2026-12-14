package entity

// CredentialKind is the entity kind of a credential.
type CredentialKind struct{}

// Type returns "credential".
func (CredentialKind) Type() Type { return "credential" }

// CredentialID identifies a credential.
type CredentialID = ID[CredentialKind]

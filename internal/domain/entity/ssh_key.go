package entity

// SSHKeyKind is the field kind of a row of ssh_keypairs. The owner of a row is the user whose
// public key it holds.
type SSHKeyKind struct{}

// FieldType returns "ssh_key".
func (SSHKeyKind) FieldType() Type { return "ssh_key" }

// SSHKeyID identifies a row of ssh_keypairs.
type SSHKeyID = FieldID[SSHKeyKind]

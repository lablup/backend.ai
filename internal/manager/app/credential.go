package app

// credentialSlot is the slot of the Credential (REST tag credentials). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type credentialSlot struct{ emptySlot }

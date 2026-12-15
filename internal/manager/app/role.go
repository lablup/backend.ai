package app

// roleSlot is the slot of the Role (REST tag roles). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type roleSlot struct{ emptySlot }

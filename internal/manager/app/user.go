package app

// userSlot is the slot of the User (REST tag users). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type userSlot struct{ emptySlot }

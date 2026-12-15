package app

// permissionSlot is the slot of the Permission (REST tag permissions). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type permissionSlot struct{ emptySlot }

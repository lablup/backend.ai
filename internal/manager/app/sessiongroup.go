package app

// sessionGroupSlot is the slot of the SessionGroup (REST tag sessiongroups). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type sessionGroupSlot struct{ emptySlot }

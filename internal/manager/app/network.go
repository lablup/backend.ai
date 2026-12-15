package app

// networkSlot is the slot of the Network (REST tag networks). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type networkSlot struct{ emptySlot }

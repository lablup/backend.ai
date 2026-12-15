package app

// imageSlot is the slot of the Image (REST tag images). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type imageSlot struct{ emptySlot }

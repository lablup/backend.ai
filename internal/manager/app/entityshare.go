package app

// entityShareSlot is the slot of the EntityShare (REST tag entityshares). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type entityShareSlot struct{ emptySlot }

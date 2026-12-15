package app

// projectSlot is the slot of the Project (REST tag projects). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type projectSlot struct{ emptySlot }

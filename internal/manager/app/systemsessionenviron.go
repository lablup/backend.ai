package app

// systemSessionEnvironSlot is the slot of the SystemSessionEnviron (REST tag systemsessionenvirons). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type systemSessionEnvironSlot struct{ emptySlot }

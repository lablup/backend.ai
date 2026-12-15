package app

// modelCardSlot is the slot of the ModelCard (REST tag modelcards). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type modelCardSlot struct{ emptySlot }

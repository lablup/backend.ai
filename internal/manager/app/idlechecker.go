package app

// idleCheckerSlot is the slot of the IdleChecker (REST tag idlecheckers). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type idleCheckerSlot struct{ emptySlot }

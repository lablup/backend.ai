package app

// userFairShareSlot is the slot of the UserFairShare (REST tag userfairshares). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type userFairShareSlot struct{ emptySlot }

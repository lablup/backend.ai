package app

// sessionProfileSlot is the slot of the SessionProfile (REST tag sessionprofiles). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type sessionProfileSlot struct{ emptySlot }

package app

// loginSessionSlot is the slot of the LoginSession (REST tag loginsessions). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type loginSessionSlot struct{ emptySlot }

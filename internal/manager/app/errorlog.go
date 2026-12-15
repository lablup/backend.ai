package app

// errorLogSlot is the slot of the ErrorLog (REST tag errorlogs). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type errorLogSlot struct{ emptySlot }

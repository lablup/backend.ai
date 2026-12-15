package app

// appConfigSlot is the slot of the AppConfig (REST tag appconfigs). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type appConfigSlot struct{ emptySlot }

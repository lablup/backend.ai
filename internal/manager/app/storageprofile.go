package app

// storageProfileSlot is the slot of the StorageProfile (REST tag storageprofiles). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type storageProfileSlot struct{ emptySlot }

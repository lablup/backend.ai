package app

// storageBackendSlot is the slot of the StorageBackend (REST tag storagebackends). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type storageBackendSlot struct{ emptySlot }

package app

// storageGroupSlot is the slot of the StorageGroup (REST tag storagegroups). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type storageGroupSlot struct{ emptySlot }

package app

// storageNamespaceSlot is the slot of the StorageNamespace (REST tag storagenamespaces). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type storageNamespaceSlot struct{ emptySlot }

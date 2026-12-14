package entity

// StorageGroupKind is the entity kind of a storage group.
type StorageGroupKind struct{}

// Type returns "storage_group".
func (StorageGroupKind) Type() Type { return "storage_group" }

// StorageGroupID identifies a storage group.
type StorageGroupID = ID[StorageGroupKind]

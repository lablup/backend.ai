package entity

// StorageBackendKind is the entity kind of a storage backend.
type StorageBackendKind struct{}

// Type returns "storage_backend".
func (StorageBackendKind) Type() Type { return "storage_backend" }

// StorageBackendID identifies a storage backend.
type StorageBackendID = ID[StorageBackendKind]

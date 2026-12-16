package entity

// StorageBackendKind is the entity kind of a storage backend.
type StorageBackendKind struct{}

// Type returns "storage_backend".
func (StorageBackendKind) Type() Type { return "storage_backend" }

// StorageBackendID identifies a storage backend.
type StorageBackendID = ID[StorageBackendKind]

// StorageBackendTypeKind is the entity kind of a storage backend type.
type StorageBackendTypeKind struct{}

// Type returns "storage_backend_type".
func (StorageBackendTypeKind) Type() Type { return "storage_backend_type" }

// StorageBackendTypeID identifies a storage backend type.
type StorageBackendTypeID = ID[StorageBackendTypeKind]

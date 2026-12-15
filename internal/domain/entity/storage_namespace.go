package entity

// StorageNamespaceKind is the entity kind of a storage namespace.
type StorageNamespaceKind struct{}

// Type returns "storage_namespace".
func (StorageNamespaceKind) Type() Type { return "storage_namespace" }

// StorageNamespaceID identifies a storage namespace.
type StorageNamespaceID = ID[StorageNamespaceKind]

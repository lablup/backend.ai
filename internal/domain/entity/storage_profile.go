package entity

// StorageProfileKind is the entity kind of a storage profile.
type StorageProfileKind struct{}

// Type returns "storage_profile".
func (StorageProfileKind) Type() Type { return "storage_profile" }

// StorageProfileID identifies a storage profile.
type StorageProfileID = ID[StorageProfileKind]

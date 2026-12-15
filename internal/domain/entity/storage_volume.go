package entity

// StorageVolumeKind is the entity kind of a storage volume.
type StorageVolumeKind struct{}

// Type returns "storage_volume".
func (StorageVolumeKind) Type() Type { return "storage_volume" }

// StorageVolumeID identifies a storage volume.
type StorageVolumeID = ID[StorageVolumeKind]

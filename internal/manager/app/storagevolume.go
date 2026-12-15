package app

// storageVolumeSlot is the slot of the StorageVolume (REST tag storagevolumes). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type storageVolumeSlot struct{ emptySlot }

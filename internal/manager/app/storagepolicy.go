package app

// storagePolicySlot is the slot of the StoragePolicy (REST tag storagepolicies). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type storagePolicySlot struct{ emptySlot }

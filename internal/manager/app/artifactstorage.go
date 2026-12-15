package app

// artifactStorageSlot is the slot of the ArtifactStorage (REST tag artifactstorages). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type artifactStorageSlot struct{ emptySlot }

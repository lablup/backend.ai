package app

// artifactRegistrySlot is the slot of the ArtifactRegistry (REST tag artifactregistries). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type artifactRegistrySlot struct{ emptySlot }

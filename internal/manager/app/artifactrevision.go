package app

// artifactRevisionSlot is the slot of the ArtifactRevision (REST tag artifactrevisions). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type artifactRevisionSlot struct{ emptySlot }

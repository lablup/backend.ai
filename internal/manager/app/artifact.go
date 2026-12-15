package app

// artifactSlot is the slot of the Artifact (REST tag artifacts). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type artifactSlot struct{ emptySlot }

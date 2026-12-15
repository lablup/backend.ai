package app

// artifactRevisionMachine is the slot of the Machine of `artifact_revisions`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func artifactRevisionMachine() machineSlot {
	return unbuilt{tbl: "artifact_revisions", typ: "artifact_revision"}
}

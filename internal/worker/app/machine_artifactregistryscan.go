package app

// artifactRegistryScanMachine is the slot of the Machine of `artifact_registry_scans`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func artifactRegistryScanMachine() machineSlot {
	return unbuilt{tbl: "artifact_registry_scans", typ: "artifact_registry_scan"}
}

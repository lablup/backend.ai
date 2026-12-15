package app

// containerRegistryNamespaceScanMachine is the slot of the Machine of `container_registry_namespace_scans`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func containerRegistryNamespaceScanMachine() machineSlot {
	return unbuilt{tbl: "container_registry_namespace_scans", typ: "container_registry_namespace_scan"}
}

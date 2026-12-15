package app

import "github.com/lablup/backend.ai/internal/domain/entity"

// containerRegistryNamespaceMachine is the slot of the Machine of `container_registry_namespaces`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func containerRegistryNamespaceMachine() machineSlot {
	return unbuilt{tbl: "container_registry_namespaces", typ: entity.ContainerRegistryNamespaceKind{}.Type()}
}

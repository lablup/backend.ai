package app

import "github.com/lablup/backend.ai/internal/domain/entity"

// containerRegistryMachine is the slot of the Machine of `container_registries`. It registers nothing until the
// entity moves: then this file builds the store and the Machine and registers it.
func containerRegistryMachine() machineSlot {
	return unbuilt{tbl: "container_registries", typ: entity.ContainerRegistryKind{}.Type()}
}

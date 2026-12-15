package app

// containerRegistrySlot is the slot of the ContainerRegistry (REST tag containerregistries). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type containerRegistrySlot struct{ emptySlot }

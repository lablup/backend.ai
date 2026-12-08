package entity

// ContainerRegistryKind is the entity kind of a container registry.
type ContainerRegistryKind struct{}

// Type returns "container_registry".
func (ContainerRegistryKind) Type() Type { return "container_registry" }

// ContainerRegistryID identifies a container registry.
type ContainerRegistryID = ID[ContainerRegistryKind]

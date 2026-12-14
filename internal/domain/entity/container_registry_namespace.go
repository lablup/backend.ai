package entity

// ContainerRegistryNamespaceKind is the entity kind of a container registry namespace.
type ContainerRegistryNamespaceKind struct{}

// Type returns "container_registry_namespace".
func (ContainerRegistryNamespaceKind) Type() Type { return "container_registry_namespace" }

// ContainerRegistryNamespaceID identifies a container registry namespace.
type ContainerRegistryNamespaceID = ID[ContainerRegistryNamespaceKind]

package entity

// ContainerRegistryNamespaceScanKind is the field kind of a row of
// container_registry_namespace_scans. The owner of a row is the namespace it scans.
type ContainerRegistryNamespaceScanKind struct{}

// FieldType returns "container_registry_namespace_scan".
func (ContainerRegistryNamespaceScanKind) FieldType() Type {
	return "container_registry_namespace_scan"
}

// ContainerRegistryNamespaceScanID identifies a row of container_registry_namespace_scans.
type ContainerRegistryNamespaceScanID = FieldID[ContainerRegistryNamespaceScanKind]

package entity

// ArtifactRegistryKind is the entity kind of an artifact registry.
type ArtifactRegistryKind struct{}

// Type returns "artifact_registry".
func (ArtifactRegistryKind) Type() Type { return "artifact_registry" }

// ArtifactRegistryID identifies an artifact registry.
type ArtifactRegistryID = ID[ArtifactRegistryKind]

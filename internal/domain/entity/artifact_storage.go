package entity

// ArtifactStorageKind is the entity kind of an artifact storage.
type ArtifactStorageKind struct{}

// Type returns "artifact_storage".
func (ArtifactStorageKind) Type() Type { return "artifact_storage" }

// ArtifactStorageID identifies an artifact storage.
type ArtifactStorageID = ID[ArtifactStorageKind]

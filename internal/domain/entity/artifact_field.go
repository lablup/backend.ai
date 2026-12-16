package entity

// ArtifactRevisionKind is the field kind of an artifact revision, a row owned by an artifact.
type ArtifactRevisionKind struct{}

// FieldType returns "artifact_revision".
func (ArtifactRevisionKind) FieldType() Type { return "artifact_revision" }

// ArtifactRevisionID identifies an artifact revision.
type ArtifactRevisionID = FieldID[ArtifactRevisionKind]

// ArtifactRegistryScanKind is the field kind of a scan request, a row owned by an artifact
// registry.
type ArtifactRegistryScanKind struct{}

// FieldType returns "artifact_registry_scan".
func (ArtifactRegistryScanKind) FieldType() Type { return "artifact_registry_scan" }

// ArtifactRegistryScanID identifies a scan request of an artifact registry.
type ArtifactRegistryScanID = FieldID[ArtifactRegistryScanKind]

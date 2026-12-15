package entity

// ArtifactKind is the entity kind of an artifact.
type ArtifactKind struct{}

// Type returns "artifact".
func (ArtifactKind) Type() Type { return "artifact" }

// ArtifactID identifies an artifact.
type ArtifactID = ID[ArtifactKind]

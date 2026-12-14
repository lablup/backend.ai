package entity

// VFolderKind is the entity kind of a vfolder.
type VFolderKind struct{}

// Type returns "vfolder".
func (VFolderKind) Type() Type { return "vfolder" }

// VFolderID identifies a vfolder.
type VFolderID = ID[VFolderKind]

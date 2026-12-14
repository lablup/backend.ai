package entity

// VFolderAutoMountKind is the entity kind of a vfolder auto mount.
type VFolderAutoMountKind struct{}

// Type returns "vfolder_auto_mount".
func (VFolderAutoMountKind) Type() Type { return "vfolder_auto_mount" }

// VFolderAutoMountID identifies a vfolder auto mount.
type VFolderAutoMountID = ID[VFolderAutoMountKind]

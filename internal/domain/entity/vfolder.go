package entity

// VFolderKind is the entity kind of a vfolder.
type VFolderKind struct{}

// Type returns "vfolder".
func (VFolderKind) Type() Type { return "vfolder" }

// VFolderID identifies a vfolder.
type VFolderID = ID[VFolderKind]

// UserDirectoryKind is the field kind of the directory of one user in a vfolder, a row owned by
// the vfolder.
type UserDirectoryKind struct{}

// FieldType returns "user_directory".
func (UserDirectoryKind) FieldType() Type { return "user_directory" }

// UserDirectoryID identifies a user directory.
type UserDirectoryID = FieldID[UserDirectoryKind]

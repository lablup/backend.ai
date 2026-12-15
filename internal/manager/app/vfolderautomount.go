package app

// vFolderAutoMountSlot is the slot of the VFolderAutoMount (REST tag vfolderautomounts). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type vFolderAutoMountSlot struct{ emptySlot }

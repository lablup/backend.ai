package app

// vFolderSlot is the slot of the VFolder (REST tag vfolders). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type vFolderSlot struct{ emptySlot }

package app

// sshKeySlot is the slot of the SSHKey (REST tag sshkeys). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type sshKeySlot struct{ emptySlot }

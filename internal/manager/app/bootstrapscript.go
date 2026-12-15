package app

// bootstrapScriptSlot is the slot of the BootstrapScript (REST tag bootstrapscripts). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type bootstrapScriptSlot struct{ emptySlot }

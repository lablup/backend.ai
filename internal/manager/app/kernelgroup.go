package app

// kernelGroupSlot is the slot of the KernelGroup (REST tag kernelgroups). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type kernelGroupSlot struct{ emptySlot }

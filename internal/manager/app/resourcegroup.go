package app

// resourceGroupSlot is the slot of the ResourceGroup (REST tag resourcegroups). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type resourceGroupSlot struct{ emptySlot }

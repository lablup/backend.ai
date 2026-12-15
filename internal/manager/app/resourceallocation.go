package app

// resourceAllocationSlot is the slot of the ResourceAllocation (REST tag resourceallocations). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type resourceAllocationSlot struct{ emptySlot }

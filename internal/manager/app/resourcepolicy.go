package app

// resourcePolicySlot is the slot of the ResourcePolicy (REST tag resourcepolicies). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type resourcePolicySlot struct{ emptySlot }

package app

// clientIPMaskingPolicySlot is the slot of the ClientIPMaskingPolicy (REST tag clientipmaskingpolicies). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type clientIPMaskingPolicySlot struct{ emptySlot }

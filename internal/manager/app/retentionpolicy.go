package app

// retentionPolicySlot is the slot of the RetentionPolicy (REST tag retentionpolicies). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type retentionPolicySlot struct{ emptySlot }

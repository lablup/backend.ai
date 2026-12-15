package app

// runtimeVariantSlot is the slot of the RuntimeVariant (REST tag runtimevariants). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type runtimeVariantSlot struct{ emptySlot }

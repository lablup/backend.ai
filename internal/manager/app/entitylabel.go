package app

// entityLabelSlot is the slot of the EntityLabel (REST tag entitylabels). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type entityLabelSlot struct{ emptySlot }

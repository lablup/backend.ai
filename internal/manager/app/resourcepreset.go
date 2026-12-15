package app

// resourcePresetSlot is the slot of the ResourcePreset (REST tag resourcepresets). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type resourcePresetSlot struct{ emptySlot }

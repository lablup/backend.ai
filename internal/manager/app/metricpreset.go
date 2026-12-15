package app

// metricPresetSlot is the slot of the MetricPreset (REST tag metricpresets). It does nothing until the
// entity moves; then this file holds its store field, build, mount and connect.
type metricPresetSlot struct{ emptySlot }

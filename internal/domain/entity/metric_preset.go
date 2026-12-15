package entity

// MetricPresetKind is the entity kind of a metric preset.
type MetricPresetKind struct{}

// Type returns "metric_preset".
func (MetricPresetKind) Type() Type { return "metric_preset" }

// MetricPresetID identifies a metric preset.
type MetricPresetID = ID[MetricPresetKind]

package entity

// MetricPresetKind is the kind, with no permission type, of a metric preset.
type MetricPresetKind struct{}

// Type returns "metric_preset".
func (MetricPresetKind) Type() Type { return "metric_preset" }

// MetricPresetID identifies a metric preset.
type MetricPresetID = ID[MetricPresetKind]

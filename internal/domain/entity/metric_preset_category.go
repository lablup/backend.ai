package entity

// MetricPresetCategoryKind is the kind, with no permission type, of a metric preset category.
type MetricPresetCategoryKind struct{}

// Type returns "metric_preset_category".
func (MetricPresetCategoryKind) Type() Type { return "metric_preset_category" }

// MetricPresetCategoryID identifies a metric preset category.
type MetricPresetCategoryID = ID[MetricPresetCategoryKind]

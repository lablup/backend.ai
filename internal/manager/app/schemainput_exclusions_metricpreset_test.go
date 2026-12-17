package app

// metricPresetExclusions lists the fields of the MetricPreset filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the category filter of a preset is not supported
func metricPresetExclusions() []string {
	return []string{
		"gql AdminMetricPresetFilter.category",
		"rest AdminMetricPresetFilter.category",
	}
}

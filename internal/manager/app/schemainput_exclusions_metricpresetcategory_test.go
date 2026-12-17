package app

// metricPresetCategoryExclusions lists the fields of the MetricPresetCategory filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the presets filter of a category is not supported
func metricPresetCategoryExclusions() []string {
	return []string{
		"gql AdminMetricPresetCategoryFilter.presets",
		"rest AdminMetricPresetCategoryFilter.presets",
	}
}

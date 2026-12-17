package app

// runtimeVariantExclusions lists the fields of the RuntimeVariant filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	runtimeVersion is not a version such as 1.2.3
func runtimeVariantExclusions() []string {
	return []string{
		"gql AdminRuntimeVariantFilter.presets.every.runtimeVersion",
		"gql AdminRuntimeVariantFilter.presets.none.runtimeVersion",
		"gql AdminRuntimeVariantFilter.presets.some.runtimeVersion",
		"rest AdminRuntimeVariantFilter.presets.every.runtime_version",
		"rest AdminRuntimeVariantFilter.presets.none.runtime_version",
		"rest AdminRuntimeVariantFilter.presets.some.runtime_version",
	}
}

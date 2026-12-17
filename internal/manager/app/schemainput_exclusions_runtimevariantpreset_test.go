package app

// runtimeVariantPresetExclusions lists the fields of the RuntimeVariantPreset filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	runtimeVersion is not a version such as 1.2.3
func runtimeVariantPresetExclusions() []string {
	return []string{
		"gql AdminRuntimeVariantPresetFilter.runtimeVersion",
		"gql RuntimeVariantPresetFilter.runtimeVersion",
		"rest AdminRuntimeVariantPresetFilter.runtime_version",
		"rest RuntimeVariantPresetFilter.runtime_version",
	}
}

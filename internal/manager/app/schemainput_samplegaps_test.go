package app

// schemaInputSampleGaps lists the fields the test cannot send a valid value for, with the reason.
// The API may accept them: the test has no sample that the store takes. A field leaves the list
// when the test gets a sample for it.
func schemaInputSampleGaps() map[string]string {
	const settings = "the settings of a filter name the keys an entity extension declares, and the test has no entity extension"
	return map[string]string{
		"gql AdminArtifactStorageFilter.settings":    settings,
		"gql AdminContainerRegistryFilter.settings":  settings,
		"rest AdminArtifactStorageFilter.settings":   settings,
		"rest AdminContainerRegistryFilter.settings": settings,
	}
}

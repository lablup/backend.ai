package app

// artifactRegistryExclusions lists the fields of the ArtifactRegistry filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	a condition on a relation or on settings is not supported
func artifactRegistryExclusions() []string {
	return []string{
		"gql AdminArtifactRegistryFilter.artifacts",
		"gql AdminArtifactRegistryFilter.settings",
		"rest AdminArtifactRegistryFilter.artifacts",
		"rest AdminArtifactRegistryFilter.settings",
	}
}

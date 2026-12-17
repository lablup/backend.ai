package app

// artifactStorageExclusions lists the fields of the ArtifactStorage filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	settings of a filter must be an object with at least one key
func artifactStorageExclusions() []string {
	return []string{
		"gql AdminArtifactStorageFilter.settings",
		"rest AdminArtifactStorageFilter.settings",
	}
}

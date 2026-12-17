package app

// artifactExclusions lists the fields of the Artifact filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	a condition on a relation or on settings is not supported
func artifactExclusions() []string {
	return []string{
		"gql AdminArtifactFilter.registry",
		"gql AdminArtifactFilter.revisions",
		"rest AdminArtifactFilter.registry",
		"rest AdminArtifactFilter.revisions",
	}
}

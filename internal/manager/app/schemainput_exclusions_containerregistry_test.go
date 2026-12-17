package app

// containerRegistryExclusions lists the fields of the ContainerRegistry filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	settings of a filter must be an object with at least one key
func containerRegistryExclusions() []string {
	return []string{
		"gql AdminContainerRegistryFilter.settings",
		"rest AdminContainerRegistryFilter.settings",
	}
}

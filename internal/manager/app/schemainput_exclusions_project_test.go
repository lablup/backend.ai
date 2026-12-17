package app

// projectExclusions lists the fields of the Project filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the filters on domain, users, containerRegistries and labels are not supported
func projectExclusions() []string {
	return []string{
		"gql AdminProjectFilter.containerRegistries",
		"gql AdminProjectFilter.domain",
		"gql AdminProjectFilter.labels",
		"gql AdminProjectFilter.users",
		"gql ScopedProjectFilter.containerRegistries",
		"gql ScopedProjectFilter.domain",
		"gql ScopedProjectFilter.labels",
		"gql ScopedProjectFilter.users",
		"rest AdminProjectFilter.container_registries",
		"rest AdminProjectFilter.domain",
		"rest AdminProjectFilter.labels",
		"rest AdminProjectFilter.users",
		"rest ScopedProjectFilter.container_registries",
		"rest ScopedProjectFilter.domain",
		"rest ScopedProjectFilter.labels",
		"rest ScopedProjectFilter.users",
	}
}

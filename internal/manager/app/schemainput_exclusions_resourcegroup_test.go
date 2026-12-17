package app

// resourceGroupExclusions lists the fields of the ResourceGroup filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the filters on domains, projects, users, sessions and deployments are not supported
func resourceGroupExclusions() []string {
	return []string{
		"gql AdminResourceGroupFilter.deployments",
		"gql AdminResourceGroupFilter.domains",
		"gql AdminResourceGroupFilter.projects",
		"gql AdminResourceGroupFilter.sessions",
		"gql AdminResourceGroupFilter.users",
		"gql ScopedResourceGroupFilter.deployments",
		"gql ScopedResourceGroupFilter.domains",
		"gql ScopedResourceGroupFilter.projects",
		"gql ScopedResourceGroupFilter.sessions",
		"gql ScopedResourceGroupFilter.users",
		"rest AdminResourceGroupFilter.deployments",
		"rest AdminResourceGroupFilter.domains",
		"rest AdminResourceGroupFilter.projects",
		"rest AdminResourceGroupFilter.sessions",
		"rest AdminResourceGroupFilter.users",
		"rest ScopedResourceGroupFilter.deployments",
		"rest ScopedResourceGroupFilter.domains",
		"rest ScopedResourceGroupFilter.projects",
		"rest ScopedResourceGroupFilter.sessions",
		"rest ScopedResourceGroupFilter.users",
	}
}

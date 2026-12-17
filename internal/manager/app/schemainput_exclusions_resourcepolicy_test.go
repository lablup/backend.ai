package app

// resourcePolicyExclusions lists the fields of the ResourcePolicy filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the filters on users, projects and domains are not supported
func resourcePolicyExclusions() []string {
	return []string{
		"gql AdminResourcePolicyFilter.domains",
		"gql AdminResourcePolicyFilter.projects",
		"gql AdminResourcePolicyFilter.users",
		"gql ScopedResourcePolicyFilter.domains",
		"gql ScopedResourcePolicyFilter.projects",
		"gql ScopedResourcePolicyFilter.users",
		"rest AdminResourcePolicyFilter.domains",
		"rest AdminResourcePolicyFilter.projects",
		"rest AdminResourcePolicyFilter.users",
		"rest ScopedResourcePolicyFilter.domains",
		"rest ScopedResourcePolicyFilter.projects",
		"rest ScopedResourcePolicyFilter.users",
	}
}

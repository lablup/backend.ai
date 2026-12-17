package app

// roleExclusions lists the fields of the Role filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the filter on the role preset of a role is not supported
func roleExclusions() []string {
	return []string{
		"gql AdminRoleFilter.rolePreset",
		"gql ScopedRoleFilter.rolePreset",
		"rest AdminRoleFilter.role_preset",
		"rest ScopedRoleFilter.role_preset",
	}
}

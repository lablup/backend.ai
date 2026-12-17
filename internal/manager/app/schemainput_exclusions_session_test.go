package app

// sessionExclusions lists the fields of the Session filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	a filter on the environ or the resource slots of the kernel groups is not supported
func sessionExclusions() []string {
	return []string{
		"gql AdminSessionFilter.kernelGroupEnviron",
		"gql AdminSessionFilter.kernelGroupResourceSlots",
		"gql ScopedSessionFilter.kernelGroupEnviron",
		"gql ScopedSessionFilter.kernelGroupResourceSlots",
		"rest AdminSessionFilter.kernel_group_environ",
		"rest AdminSessionFilter.kernel_group_resource_slots",
		"rest ScopedSessionFilter.kernel_group_environ",
		"rest ScopedSessionFilter.kernel_group_resource_slots",
	}
}

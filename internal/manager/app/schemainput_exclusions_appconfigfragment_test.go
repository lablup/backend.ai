package app

// appConfigFragmentExclusions lists the fields of the AppConfigFragment filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the labels and definition conditions of a fragment filter are not supported
func appConfigFragmentExclusions() []string {
	return []string{
		"gql AdminAppConfigFragmentFilter.definition",
		"gql AdminAppConfigFragmentFilter.labels",
		"gql ScopedAppConfigFragmentFilter.definition",
		"gql ScopedAppConfigFragmentFilter.labels",
		"rest AdminAppConfigFragmentFilter.definition",
		"rest AdminAppConfigFragmentFilter.labels",
		"rest ScopedAppConfigFragmentFilter.definition",
		"rest ScopedAppConfigFragmentFilter.labels",
	}
}

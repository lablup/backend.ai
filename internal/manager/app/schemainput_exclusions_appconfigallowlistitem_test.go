package app

// appConfigAllowListItemExclusions lists the fields of the AppConfigAllowListItem filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the labels condition of a filter is not supported
func appConfigAllowListItemExclusions() []string {
	return []string{
		"gql AdminAppConfigAllowListItemFilter.labels",
		"rest AdminAppConfigAllowListItemFilter.labels",
	}
}

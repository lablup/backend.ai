package app

// appConfigDefinitionExclusions lists the fields of the AppConfigDefinition filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the labels condition of a filter is not supported
func appConfigDefinitionExclusions() []string {
	return []string{
		"gql AdminAppConfigDefinitionFilter.labels",
		"rest AdminAppConfigDefinitionFilter.labels",
	}
}

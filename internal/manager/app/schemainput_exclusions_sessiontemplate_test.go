package app

// sessionTemplateExclusions lists the fields of the SessionTemplate filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the filters on kernelGroups and labels are not supported
//	the filters on kernel_groups and labels are not supported
func sessionTemplateExclusions() []string {
	return []string{
		"gql AdminSessionTemplateFilter.kernelGroups",
		"gql AdminSessionTemplateFilter.labels",
		"gql ScopedSessionTemplateFilter.kernelGroups",
		"gql ScopedSessionTemplateFilter.labels",
		"rest AdminSessionTemplateFilter.kernel_groups",
		"rest AdminSessionTemplateFilter.labels",
		"rest ScopedSessionTemplateFilter.kernel_groups",
		"rest ScopedSessionTemplateFilter.labels",
	}
}

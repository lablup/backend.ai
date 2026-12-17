package app

// systemSessionEnvironExclusions lists the fields of the SystemSessionEnviron filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	Or with an empty condition
func systemSessionEnvironExclusions() []string {
	return []string{
		"gql AdminSystemSessionEnvironFilter",
		"gql ScopedSystemSessionEnvironFilter",
	}
}

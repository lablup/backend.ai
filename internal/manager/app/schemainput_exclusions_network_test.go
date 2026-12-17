package app

// networkExclusions lists the fields of the Network filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	Or with an empty condition
func networkExclusions() []string {
	return []string{
		"gql AdminNetworkFilter",
	}
}

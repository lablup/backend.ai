package app

// sessionGroupExclusions lists the fields of the SessionGroup filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	the sessions filter of a session group is not supported
func sessionGroupExclusions() []string {
	return []string{
		"gql AdminSessionGroupFilter.sessions",
		"rest AdminSessionGroupFilter.sessions",
	}
}

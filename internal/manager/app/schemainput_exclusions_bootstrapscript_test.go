package app

// bootstrapScriptExclusions lists the fields of the BootstrapScript filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	Or with an empty condition
func bootstrapScriptExclusions() []string {
	return []string{
		"gql ScopedBootstrapScriptFilter",
	}
}

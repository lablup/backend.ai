package app

// agentExclusions lists the fields of the Agent filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	filtering the agents by their sessions or kernels is not supported
func agentExclusions() []string {
	return []string{
		"gql AdminAgentFilter.kernels",
		"gql AdminAgentFilter.sessions",
		"gql ScopedAgentFilter.kernels",
		"gql ScopedAgentFilter.sessions",
		"rest AdminAgentFilter.kernels",
		"rest AdminAgentFilter.sessions",
		"rest ScopedAgentFilter.kernels",
		"rest ScopedAgentFilter.sessions",
	}
}

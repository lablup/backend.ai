package app

// readsBeforeCheck lists the operations whose request the schema input test cannot take as far as
// the search statement, with the reason. The cells of these operations are checked by the store
// tests of their entity. A store that builds its search statement first leaves the list.
func readsBeforeCheck() map[string]string {
	const (
		statement       = "the store runs a statement of its own (the scopes or a parent row) before it builds the search statement"
		answers         = "the error of a scope is the error of its item in a 200 response, raised before the search statement"
		personalProject = "the store reads the personal project of the acting user before the pipeline read"
		notImplemented  = "the handler answers 501 until the login method management Story fills it in (remove then)"
	)
	return map[string]string{
		"POST /v2/vfolders/my/search": personalProject,
		"Query.myVFolders":            personalProject,
		// Temporary: remove this line when the login method management Story implements the search.
		"POST /v2/auth-providers/search":                                notImplemented,
		"POST /v2/agent-resources/aggregate":                            statement,
		"POST /v2/agent-resources/scoped/search":                        statement,
		"POST /v2/agent-resources/search":                               statement,
		"POST /v2/agents/scoped/search":                                 statement,
		"POST /v2/credentials/scoped/search":                            statement,
		"POST /v2/domain-fair-shares/scoped/search":                     statement,
		"POST /v2/entity-shares/my/search":                              statement,
		"POST /v2/images/public/search":                                 statement,
		"POST /v2/images/scoped/search":                                 statement,
		"POST /v2/model-cards/scoped/search":                            statement,
		"POST /v2/model-cards/{model_card_id}/available-presets/search": statement,
		"POST /v2/networks/scoped/search":                               statement,
		"POST /v2/project-fair-shares/scoped/search":                    statement,
		"POST /v2/project-fair-shares/search":                           statement,
		"POST /v2/projects/my/search":                                   statement,
		"POST /v2/resource-allocations/aggregate":                       statement,
		"POST /v2/resource-allocations/scoped/search":                   statement,
		"POST /v2/resource-allocations/search":                          statement,
		"POST /v2/resource-presets/scoped/search":                       statement,
		"POST /v2/session-groups/scoped/search":                         statement,
		"POST /v2/sessions/scoped/search":                               statement,
		"POST /v2/sessions/{session_id}/kernel-groups/search":           statement,
		"POST /v2/sessions/{session_id}/kernels/search":                 statement,
		"POST /v2/user-fair-shares/scoped/search":                       statement,
		"POST /v2/vfolders/scoped/search":                               statement,
		"Query.adminAgentResourceAggregate":                             statement,
		"Query.adminAgentResources":                                     statement,
		"Query.adminProjectFairShares":                                  statement,
		"Query.adminResourceAllocationAggregate":                        statement,
		"Query.adminResourceAllocations":                                statement,
		"Query.myEntityShares":                                          statement,
		"Query.myProjects":                                              statement,
		"Query.publicImages":                                            statement,
		"Query.scopedAgentResources":                                    statement,
		"Query.scopedAgents":                                            statement,
		"Query.scopedCredentials":                                       statement,
		"Query.scopedDomainFairShares":                                  statement,
		"Query.scopedImages":                                            statement,
		"Query.scopedModelCards":                                        statement,
		"Query.scopedNetworks":                                          statement,
		"Query.scopedProjectFairShares":                                 statement,
		"Query.scopedResourceAllocations":                               statement,
		"Query.scopedResourcePresets":                                   statement,
		"Query.scopedSessionGroups":                                     statement,
		"Query.scopedSessions":                                          statement,
		"Query.scopedUserFairShares":                                    statement,
		"Query.scopedVFolders":                                          statement,
		"POST /v2/agent-resources/scoped/aggregate":                     answers,
		"POST /v2/deployments/scoped/aggregate":                         answers,
		"POST /v2/resource-allocations/scoped/aggregate":                answers,
		"POST /v2/sessions/scoped/aggregate":                            answers,
		"Query.scopedAgentResourceAggregates":                           answers,
		"Query.scopedDeploymentAggregates":                              answers,
		"Query.scopedResourceAllocationAggregates":                      answers,
		"Query.scopedSessionAggregates":                                 answers,
	}
}

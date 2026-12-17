package app

// deploymentExclusions lists the fields of the Deployment filter and order inputs that the API rejects today.
// Why the API rejects them:
//
//	Exists needs a Spec with one id or key column
func deploymentExclusions() []string {
	return []string{
		"gql AdminDeploymentFilter.replicas.every.healthState",
		"gql AdminDeploymentFilter.replicas.every.sessionId",
		"gql AdminDeploymentFilter.replicas.none.healthState",
		"gql AdminDeploymentFilter.replicas.none.sessionId",
		"gql AdminDeploymentFilter.replicas.some.healthState",
		"gql AdminDeploymentFilter.replicas.some.sessionId",
		"gql ScopedDeploymentFilter.replicas.every.healthState",
		"gql ScopedDeploymentFilter.replicas.every.sessionId",
		"gql ScopedDeploymentFilter.replicas.none.healthState",
		"gql ScopedDeploymentFilter.replicas.none.sessionId",
		"gql ScopedDeploymentFilter.replicas.some.healthState",
		"gql ScopedDeploymentFilter.replicas.some.sessionId",
		"rest AdminDeploymentFilter.replicas.every.health_state",
		"rest AdminDeploymentFilter.replicas.every.session_id",
		"rest AdminDeploymentFilter.replicas.none.health_state",
		"rest AdminDeploymentFilter.replicas.none.session_id",
		"rest AdminDeploymentFilter.replicas.some.health_state",
		"rest AdminDeploymentFilter.replicas.some.session_id",
		"rest ScopedDeploymentFilter.replicas.every.health_state",
		"rest ScopedDeploymentFilter.replicas.every.session_id",
		"rest ScopedDeploymentFilter.replicas.none.health_state",
		"rest ScopedDeploymentFilter.replicas.none.session_id",
		"rest ScopedDeploymentFilter.replicas.some.health_state",
		"rest ScopedDeploymentFilter.replicas.some.session_id",
	}
}

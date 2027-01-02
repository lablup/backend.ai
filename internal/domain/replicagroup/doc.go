// Package replicagroup holds the kind and the ID of a replica group and the values an execution
// environment takes and answers to run the replica groups of deployments: the spec to apply, the
// scale, the report and the reply. A replica group is a field of a deployment with no node in the
// permission graph, so its kind is not in internal/domain/entity. Its ReplicaState is the state an
// environment reports, apart from the state of a replica row in package deployment. It imports
// internal/domain/{entity,container,metricsendpoint} only.
package replicagroup

// Package replicagroup holds the values an execution environment takes and answers to run the
// replica groups of deployments: the spec to apply, the scale, the report and the reply. It is
// apart from package deployment, whose ReplicaState is the state of a replica row. It imports
// internal/domain/{entity,container,deployment} only.
package replicagroup

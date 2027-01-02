package logquery

import "github.com/lablup/backend.ai/internal/domain/metric"

// The labels the logs of a session have, named as those of its metrics.
const (
	LabelDomain                = metric.LabelDomain
	LabelProject               = metric.LabelProject
	LabelUser                  = metric.LabelUser
	LabelDeployment            = metric.LabelDeployment
	LabelSession               = metric.LabelSession
	LabelKernel                = metric.LabelKernel
	LabelSessionlessDeployment = metric.LabelSessionlessDeployment
	// LabelReplicaGroup is the replica group of the replica a line is of.
	LabelReplicaGroup = metric.LabelPrefix + "replica_group_id"
	// LabelRuntime is the id the execution environment has for the replica, the UID of its Pod. Only
	// the lines of a replica without a session have it.
	LabelRuntime = metric.LabelPrefix + "runtime_id"
)

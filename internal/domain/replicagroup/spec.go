package replicagroup

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/container"
	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
)

// ReplicaGroupSpec is the content a replica group is applied with.
type ReplicaGroupSpec struct {
	Group      ReplicaGroupID
	Deployment entity.DeploymentID
	Target     deploymententity.RevisionID
	// Revisions are Target and the earlier revisions that still have replicas.
	Revisions     []RevisionSpec
	ResourceGroup entity.ResourceGroupID
	// MaxSurge is how many more may run during a replacement.
	MaxSurge int32
	// MaxUnavailable is how many may be missing during a replacement.
	MaxUnavailable int32
}

// RevisionSpec is one revision of a replica group.
type RevisionSpec struct {
	Revision  deploymententity.RevisionID
	Container container.ContainerSpec
	Cluster   ReplicaCluster
	// Drain is how long a replica waits for its termination after it left the requests.
	Drain time.Duration
	// Metrics is where the metrics of a replica are read; nil for none.
	Metrics *metricsendpoint.Endpoint
}

// ReplicaCluster is the containers that make one replica.
type ReplicaCluster struct {
	// Size of 2 or more needs Capabilities.MultiContainerReplicas.
	Size int32
	// SingleNode runs all of them on one node.
	SingleNode bool
}

// Scale has one of Fixed and Auto, so that one side writes the number.
type Scale struct {
	Fixed *FixedScale
	Auto  *AutoScale
}

// FixedScale is a number of replicas set directly.
type FixedScale struct {
	Replicas int32
	// Slots is the place of each replica. It is filled only when the environment does not
	// choose the nodes.
	Slots []ReplicaSlot
}

// ReplicaSlot is the place of one replica.
type ReplicaSlot struct {
	ID       string
	Revision deploymententity.RevisionID
	Agent    entity.AgentID
}

// AutoScale leaves the number to the environment within a range and by rules.
type AutoScale struct {
	// Min and Max are the range approved by the usage limit, 1 or more. During a replacement
	// both are the current number.
	Min, Max int32
	Rules    []deploymententity.AutoScalingRuleID
}

// Reply is the answer to a request. Rejected is a request that does not succeed on a retry; what
// is to be retried is an error.
type Reply struct {
	Rejected bool
	// Code is the reason code the API shows as it is.
	Code    string
	Message string
}

package deployment

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// Backoff is the interval before the next attempt after a failure.
type Backoff struct {
	Base time.Duration
	Max  time.Duration
}

// Row is the state and the request of one deployment.
type Row = worker.Row[State, DesiredState]

// Step names a transition of the deployment: its phase and the states and the request it moves
// between.
type Step struct {
	Phase   string
	From    State
	To      State
	Desired DesiredState
}

// GroupRow is the state of one replica group. A replica group has no request.
type GroupRow = worker.Row[GroupState, lifecycle.DesiredState]

// GroupStep names a transition of the replica group: its phase and the states it moves between.
type GroupStep struct {
	Phase string
	From  GroupState
	To    GroupState
}

// ReplicaRow is the state of one replica. A replica has no request.
type ReplicaRow = worker.Row[ReplicaState, lifecycle.DesiredState]

// ReplicaStep names a transition of the replica: its phase and the states it moves between.
type ReplicaStep struct {
	Phase string
	From  ReplicaState
	To    ReplicaState
}

// Shifted is the deployments a traffic move changed and the ones it found nothing to do for.
type Shifted struct {
	Moved   []entity.DeploymentID
	Waiting []entity.DeploymentID
}

// Scaled is what scaling replica groups did: the groups whose replicas changed and the groups
// whose session creation was refused. A refusal writes the failure row of the group.
type Scaled struct {
	Changed  []ReplicaGroupID
	Rejected []ReplicaGroupID
}

// AutoScaled is what auto scaling did: the deployments whose replica count changed and the
// deployments whose metric could not be read. The latter keep their count and get a failure row.
type AutoScaled struct {
	Changed []entity.DeploymentID
	Failed  []entity.DeploymentID
}

// MetricReading is what reading the metric of a rule gave. Found is false when the answer holds
// no value; Failure is set when the metric could not be read.
type MetricReading struct {
	Value   float64
	Found   bool
	Failure *MetricFailure
}

// MetricFailure is why a metric could not be read. Reason is the text of the failure row and
// holds no address of the metric store; Err is the cause, for the log. StoreDown is true when
// the metric store itself failed, so asking it again in the same pass would fail the same way.
type MetricFailure struct {
	Reason    string
	Err       error
	StoreDown bool
}

// Scan is what the candidate query of an Action takes: the backoff, the targets to skip and the
// most targets to return.
type Scan[K entity.Kind] struct {
	Backoff Backoff
	Skip    []entity.ID[K]
	Limit   int
}

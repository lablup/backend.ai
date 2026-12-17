// Package network holds the types and the pure rules of the network entity: the row as the
// layers see it, the inputs of the operations and their checks, the search input, the operations
// the gate decides, and the lifecycle values the worker moves (the states, the desired state
// and the transitions). It does not open a transaction or run SQL. It imports
// internal/domain/{entity,query,errcode,rbac,worker} only.
package network

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// Type is the entity type of a network.
func Type() entity.Type { return entity.NetworkKind{}.Type() }

// State is the state of a network.
type State string

// The network states.
const (
	StateCreating State = "creating"
	StateReady    State = "ready"
	StateFailed   State = "failed"
	StatePurging  State = "purging"
)

// DesiredState is the request the worker handles. NoRequest is the NULL of the column.
type DesiredState string

// The desired states.
const (
	NoRequest     DesiredState = ""
	DesiredPurged DesiredState = "purged"
)

// The phases of the transitions and the Actions of a network.
const (
	PhaseReady        = "ready"
	PhaseFail         = "fail"
	PhaseBeginPurge   = "begin_purge"
	PhasePurge        = "purge"
	PhaseCreateObject = "create_network"
	PhasePurgeObject  = "purge_network"
	PhaseObserve      = "observe"
)

// ObjectKind is the external_kind of the runtime object of a network; its name (external_id)
// is the id of the network.
const ObjectKind = "network"

// ObservedState is the state of a network the runtime reports.
type ObservedState string

// The observed states of a network. Absent is not stored: the runtime does not know the
// network.
const (
	ObservedCreated ObservedState = "created"
	ObservedDeleted ObservedState = "deleted"
	ObservedFailed  ObservedState = "failed"
	ObservedAbsent  ObservedState = "absent"
)

// Observed is the JSON of the `observed` column of the runtime object of a network.
type Observed struct {
	Options   map[string]string `json:"options,omitempty"`
	ErrorCode string            `json:"error_code,omitempty"`
	Message   string            `json:"message,omitempty"`
}

// Transition is a transition of a network.
type Transition = worker.Transition[State, DesiredState]

// Transitions returns the transitions the worker applies to a network, in priority order of
// one (From, Desired). The create transition is the API's.
func Transitions() []Transition {
	return []Transition{
		{Phase: PhaseReady, From: StateCreating, Desired: NoRequest, To: StateReady},
		{Phase: PhaseFail, From: StateCreating, Desired: NoRequest, To: StateFailed},
		{Phase: PhaseBeginPurge, From: StateCreating, Desired: DesiredPurged, To: StatePurging},
		{Phase: PhaseBeginPurge, From: StateReady, Desired: DesiredPurged, To: StatePurging},
		{Phase: PhaseBeginPurge, From: StateFailed, Desired: DesiredPurged, To: StatePurging},
		{Phase: PhasePurge, From: StatePurging, Desired: DesiredPurged, Removes: true},
	}
}

// Reply is the answer of the runtime to a request it accepted for handling. Rejected means
// the runtime will not do the request, whatever the number of attempts.
type Reply struct {
	Rejected bool
	Code     string
	Message  string
}

// Request asks the runtime to create the network of a name. EnvironmentID is the execution
// environment that holds the network: the stored one, or at create the environment of the agents
// of the kernels that use it. It is nil for a network no environment holds, which the default
// runtime serves. Mixed is true when those agents belong to more than one environment: no runtime
// can hold such a network, so the create is rejected. Pending is true while a kernel that uses
// the network has no agent, so its environment is not known yet.
type Request struct {
	Name          string
	Driver        string
	ID            entity.NetworkID
	EnvironmentID *entity.ExecutionEnvironmentID
	Mixed         bool
	Pending       bool
}

// Target names a network in a runtime and the execution environment whose runtime holds it.
type Target struct {
	Name          string
	EnvironmentID *entity.ExecutionEnvironmentID
}

// CodeMixedEnvironments is the code of the rejection of a network whose kernels are placed in
// more than one execution environment.
const CodeMixedEnvironments = "mixed_execution_environments"

// CodeWaitingForPlacement is the code of the wait of a create until every kernel that uses the
// network has an agent.
const CodeWaitingForPlacement = "waiting_for_placement"

// Report is what the runtime knows of a network.
type Report struct {
	Name    string
	State   ObservedState
	Options map[string]string
}

// Outcome is what an operation did for the networks of one Step: the networks it moved and the
// networks that wait for a session that names them. A network in neither is stale.
type Outcome struct {
	Moved   []entity.NetworkID
	Waiting []entity.NetworkID
}

// Answer is what the runtime answered to the request of one network: nothing when it took the
// request, Reply.Rejected when it gave up on it, Err when the call failed and is retried.
type Answer struct {
	ID    entity.NetworkID
	Reply Reply
	Err   string
	// Code is the error code recorded with Err; empty is the code of an unavailable runtime.
	Code string
}

// ActionOutcome is what recording the answers did: the networks whose request failed and is
// retried, and the networks whose observation changed because the runtime gave up.
type ActionOutcome struct {
	Retry   []entity.NetworkID
	Applied []entity.NetworkID
}

// Scan is what a candidate query is asked: the backoff of a failure row and the most rows to
// return.
type Scan struct {
	Base    time.Duration
	Maximum time.Duration
	Limit   int
}

// ActionScan is the scan of an Action, which leaves out Skip.
type ActionScan struct {
	Scan
	Phase string
	Skip  []entity.NetworkID
}

// Answers are the answers of the runtime to the requests of an Action of the networks IDs in
// State.
type Answers struct {
	Phase string
	State State
	IDs   []entity.NetworkID
	List  []Answer
}

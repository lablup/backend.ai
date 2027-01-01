package agent

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxBulkItems is the number of items of a partial bulk operation.
const MaxBulkItems = 100

// Status is the status an agent reported, or LOST for one that stopped reporting. It is the
// observed state of the agent's runtime object, in lower case.
type Status string

// The statuses. The report sets alive, restarting and terminated; the worker sets lost.
const (
	StatusAlive      Status = "alive"
	StatusLost       Status = "lost"
	StatusRestarting Status = "restarting"
	StatusTerminated Status = "terminated"
)

// Statuses lists the valid statuses.
func Statuses() []Status {
	return []Status{StatusAlive, StatusLost, StatusRestarting, StatusTerminated}
}

// Valid reports whether s is one of the statuses.
func (s Status) Valid() bool { return slices.Contains(Statuses(), s) }

// Gone reports whether the agent is not running: a LOST or TERMINATED agent may be purged.
func (s Status) Gone() bool { return s == StatusLost || s == StatusTerminated }

// ComputePlugin is a compute plugin an agent reports and its value, a JSON text.
type ComputePlugin struct {
	Name  string
	Value string
}

// Agent is a node that runs kernels. One resource group owns it.
type Agent struct {
	ID              entity.AgentID
	Name            string
	ResourceGroupID entity.ResourceGroupID
	Schedulable     bool
	Status          Status
	FirstContactAt  *time.Time
	Region          *string
	Addr            *string
	PublicHost      *string
	Architecture    string
	Version         string
	ComputePlugins  []ComputePlugin
	Resources       []Resource
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Type is the entity type of an agent.
func Type() entity.Type { return entity.AgentKind{}.Type() }

// ResourceKind is the field kind of an agent resource.
type ResourceKind struct{}

// FieldType is the entity type name of an agent resource.
func (ResourceKind) FieldType() entity.Type { return "agent_resource" }

// ResourceID is the identifier of an agent resource row.
type ResourceID = entity.FieldID[ResourceKind]

// ResourceType is the entity type of an agent resource.
func ResourceType() entity.Type { return ResourceKind{}.FieldType() }

// Resource is the capacity and the occupied quantities of one resource slot of an agent. The
// quantities are decimal texts.
type Resource struct {
	ID          ResourceID
	AgentID     entity.AgentID
	SlotName    string
	Capacity    string
	Prereserved string
	Reserved    string
	Used        string
	Free        string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// UpdateInput is the input of an update: the fields an administrator writes. A field that is
// nil stays.
type UpdateInput struct {
	Schedulable *bool
}

// IsEmpty reports whether the input has no field.
func (in UpdateInput) IsEmpty() bool { return in.Schedulable == nil }

// Validate checks the input: it has at least one field.
func (in UpdateInput) Validate() error {
	if in.IsEmpty() {
		return Invalid(errcode.Update, "the update has no field")
	}
	return nil
}

// UpdateItem is one agent of a partial bulk update.
type UpdateItem struct {
	ID    entity.AgentID
	Input UpdateInput
}

// ItemID is the agent the item updates.
func (it UpdateItem) ItemID() entity.AgentID { return it.ID }

// ItemInput is the input of the item.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// MovePolicy is what a move does with the sessions that block it.
type MovePolicy string

// The policies. Reschedule is not supported.
const (
	PolicyTerminate  MovePolicy = "terminate"
	PolicyReschedule MovePolicy = "reschedule"
)

// MoveInput is the input of moving an agent to another resource group.
type MoveInput struct {
	ID              entity.AgentID
	ResourceGroupID entity.ResourceGroupID
	Policy          MovePolicy
	Force           bool
}

// Validate checks the input: only the policy terminate is supported.
func (in MoveInput) Validate() error {
	if in.Policy == PolicyReschedule {
		return Invalid(errcode.Update, "the policy RESCHEDULE is not supported")
	}
	return nil
}

// MoveResult is the answer of a move: the agent after it, the sessions that blocked the move
// and the ones the move set to be terminated.
type MoveResult struct {
	Agent                 Agent
	ConflictingSessionIDs []uuid.UUID
	TerminatingSessionIDs []uuid.UUID
}

// Invalid is the invalid input error of an agent operation.
func Invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and an agent once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.AgentID) error {
	if len(ids) == 0 || len(ids) > MaxBulkItems {
		return Invalid(op, fmt.Sprintf("a partial bulk operation takes 1 to %d agents, got %d", MaxBulkItems, len(ids)))
	}
	seen := make(map[entity.AgentID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return Invalid(op, "an agent is given twice")
		}
		seen[id] = struct{}{}
	}
	return nil
}

// PurgeBlocked is the conflict of purging an agent that still runs, or that kernels or replicas
// refer to.
func PurgeBlocked(msg string) error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).WithMsg(msg)
}

// PurgeReferred is the conflict of purging an agent that kernels kernels and replicas replicas
// refer to.
func PurgeReferred(kernels, replicas int64) error {
	var parts []string
	if kernels > 0 {
		parts = append(parts, fmt.Sprintf("%d kernels", kernels))
	}
	if replicas > 0 {
		parts = append(parts, fmt.Sprintf("%d replicas", replicas))
	}
	return PurgeBlocked(strings.Join(parts, " and ") + " still refer to the agent")
}

// CheckPurgeable refuses an agent that is not LOST or TERMINATED.
func CheckPurgeable(status Status) error {
	if status.Gone() {
		return nil
	}
	return PurgeBlocked("an agent can be purged only when it is LOST or TERMINATED, this one is " + string(status))
}

// MoveBlocked is the conflict of moving an agent that sessions or deployments hold. The message
// names the sessions.
func MoveBlocked(sessions []uuid.UUID, deployments int) error {
	msg := fmt.Sprintf("the agent has active kernels or is designated by %d unfinished sessions and %d deployments of another resource group: %v; move it with force", len(sessions), deployments, sessions)
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg(msg)
}

// MoveBlockedByReplicas is the conflict of moving an agent that runs replicas without a session.
// The message names their deployments.
func MoveBlockedByReplicas(deployments []uuid.UUID) error {
	msg := fmt.Sprintf("the agent runs replicas of these deployments: %v", deployments)
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg(msg)
}

// MoveOtherCluster is the conflict of a move of an agent to a resource group whose execution
// environment is not the one of the agent.
func MoveOtherCluster() error {
	msg := "the agent cannot move to a resource group of another execution environment"
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg(msg)
}

// MoveLabeled is the conflict of a move of an agent that has a node label value: its resource
// group follows the label of its node.
func MoveLabeled(value string) error {
	msg := fmt.Sprintf("the resource group of the agent follows the node label value %q; change the label of the node to move it", value)
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg(msg)
}

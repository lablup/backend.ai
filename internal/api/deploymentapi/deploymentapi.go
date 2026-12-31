package deploymentapi

import (
	"github.com/google/uuid"

	"context"
	"encoding/json"
	"math"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Ops are the operations of the deployment the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Getter[entity.DeploymentID, deployment.Deployment]
	capability.Updater[entity.DeploymentID, deployment.UpdateInput, deployment.UpdateItem, deployment.Deployment]
	capability.GlobalOffsetSearcher[deployment.SearchInput, deployment.Deployment]
	Terminator
	Purger
	Creator
	Scoped
	Agents
	Revisions
	Rules
	Groups
	Models
	DeploymentGroups
}

// DeploymentGroups reads deployment groups.
type DeploymentGroups interface {
	GetDeploymentGroup(ctx context.Context, id deploymentgroup.DeploymentGroupID) (deployment.DeploymentGroup, error)
	BulkGetDeploymentGroup(ctx context.Context, ids []deploymentgroup.DeploymentGroupID) (query.Partial[deploymentgroup.DeploymentGroupID, deployment.DeploymentGroup], error)
	GlobalSearchDeploymentGroups(ctx context.Context, in deployment.DeploymentGroupSearchInput) (query.Result[deployment.DeploymentGroup], error)
	ScopedSearchDeploymentGroups(ctx context.Context, scope deployment.Scope, in deployment.DeploymentGroupSearchInput) (query.Result[deployment.DeploymentGroup], error)
	MySearchDeploymentGroups(ctx context.Context, in deployment.DeploymentGroupSearchInput) (query.Result[deployment.DeploymentGroup], error)
	CreateDeploymentGroup(ctx context.Context, in deployment.CreateDeploymentGroupInput) (deployment.DeploymentGroup, error)
	AddDeploymentGroupComponent(ctx context.Context, in deployment.AddDeploymentGroupComponentInput) (deployment.DeploymentGroup, error)
	RemoveDeploymentGroupComponent(ctx context.Context, in deployment.RemoveDeploymentGroupComponentInput) (deployment.DeploymentGroup, error)
	TerminateDeploymentGroup(ctx context.Context, id deploymentgroup.DeploymentGroupID) (deployment.DeploymentGroup, error)
	PartialBulkTerminateDeploymentGroup(ctx context.Context, ids []deploymentgroup.DeploymentGroupID) (query.Partial[deploymentgroup.DeploymentGroupID, deployment.DeploymentGroup], error)
	PurgeDeploymentGroup(ctx context.Context, id deploymentgroup.DeploymentGroupID) (deployment.DeploymentGroup, error)
}

// Models runs the operations of model deployments and their model revisions.
type Models interface {
	GlobalSearchModels(ctx context.Context, in deployment.ModelSearchInput) (query.Result[deployment.ModelDeployment], error)
	ScopedSearchModels(ctx context.Context, scope deployment.Scope, in deployment.ModelSearchInput) (query.Result[deployment.ModelDeployment], error)
	MySearchModels(ctx context.Context, in deployment.ModelSearchInput) (query.Result[deployment.ModelDeployment], error)
	GlobalAggregateModels(ctx context.Context, in deployment.ModelAggregateInput) (query.AggregateResult, error)
	ScopedAggregateModels(ctx context.Context, scopes []deployment.Scope, in deployment.ModelAggregateInput) ([]deployment.ScopedAggregate, error)
	CreateModel(ctx context.Context, in deployment.CreateInput) (deployment.ModelDeployment, error)
	GetModel(ctx context.Context, id entity.DeploymentID) (deployment.ModelDeployment, error)
	BulkGetModel(ctx context.Context, ids []entity.DeploymentID) (query.Partial[entity.DeploymentID, deployment.ModelDeployment], error)
	SearchModelRevisions(ctx context.Context, id entity.DeploymentID, page query.Page, skip query.Skip) (query.Result[deployment.ModelRevision], error)
	BulkGetModelRevision(ctx context.Context, ids []deployment.ModelRevisionID) (query.Partial[deployment.ModelRevisionID, deployment.ModelRevision], error)
	ModelChanges
}

// ModelChanges changes model deployments.
type ModelChanges interface {
	AddModelRevision(ctx context.Context, in deployment.AddModelRevisionInput) (deployment.ModelRevision, error)
	ActivateModelRevision(ctx context.Context, in deployment.ActivateModelInput) (deployment.ModelDeployment, error)
	UpdateModel(ctx context.Context, id entity.DeploymentID, in deployment.ModelUpdateInput) (deployment.ModelDeployment, error)
	PartialBulkUpdateModel(ctx context.Context, items []deployment.ModelUpdateItem) (query.Partial[entity.DeploymentID, deployment.ModelDeployment], error)
	TerminateModel(ctx context.Context, id entity.DeploymentID, in deployment.TerminateInput) (deployment.ModelDeployment, error)
	PartialBulkTerminateModel(ctx context.Context, in deployment.BulkTerminateModelInput) (query.Partial[entity.DeploymentID, deployment.ModelDeployment], error)
	PurgeModel(ctx context.Context, id entity.DeploymentID) (deployment.ModelDeployment, error)
}

// Creator creates a deployment and changes its target revision.
type Creator interface {
	Create(ctx context.Context, in deployment.CreateInput) (deployment.Deployment, error)
	ActivateRevision(ctx context.Context, in deployment.ActivateInput) (deployment.Deployment, error)
}

// Scoped is the search and the aggregate of the deployments of scopes and of the acting user.
type Scoped interface {
	ScopedSearch(ctx context.Context, scope deployment.Scope, in deployment.SearchInput) (query.Result[deployment.Deployment], error)
	MySearch(ctx context.Context, in deployment.SearchInput) (query.Result[deployment.Deployment], error)
	GlobalAggregate(ctx context.Context, in deployment.AggregateInput) (query.AggregateResult, error)
	ScopedAggregate(ctx context.Context, scopes []deployment.Scope, in deployment.AggregateInput) ([]deployment.ScopedAggregate, error)
}

// Agents is the link of agents to a deployment.
type Agents interface {
	LinkAgent(ctx context.Context, p deployment.AgentPair) (deployment.AgentPair, error)
	UnlinkAgent(ctx context.Context, p deployment.AgentPair) (deployment.AgentPair, error)
	PartialBulkLinkAgent(ctx context.Context, pairs []deployment.AgentPair) (deployment.AgentPairs, error)
	PartialBulkUnlinkAgent(ctx context.Context, pairs []deployment.AgentPair) (deployment.AgentPairs, error)
	BulkGetAgent(ctx context.Context, pairs []deployment.AgentPair) (query.Partial[deployment.AgentPair, deployment.AgentPair], error)
	SearchAgents(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.AgentFilter, deployment.AgentOrder]) (query.Result[deployment.Agent], error)
}

// Revisions is the add and the read of the revisions of a deployment.
type Revisions interface {
	AddRevision(ctx context.Context, in deployment.AddRevisionInput) (deployment.Revision, error)
	GetRevision(ctx context.Context, id deployment.RevisionID) (deployment.Revision, error)
	SearchRevisions(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]) (query.Result[deployment.Revision], error)
	AdminSearchRevisions(ctx context.Context, in deployment.Search[deployment.RevisionFilter, deployment.RevisionOrder]) (query.Result[deployment.Revision], error)
	BulkGetRevision(ctx context.Context, ids []deployment.RevisionID) (query.Partial[deployment.RevisionID, deployment.Revision], error)
}

// Rules is the auto scaling rules of a deployment.
type Rules interface {
	CreateRule(ctx context.Context, id entity.DeploymentID, in deployment.RuleInput) (deployment.AutoScalingRule, error)
	SearchRules(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.RuleFilter, deployment.RuleOrder]) (query.Result[deployment.AutoScalingRule], error)
	UpdateRule(ctx context.Context, id deployment.AutoScalingRuleID, in deployment.RuleUpdate) (deployment.AutoScalingRule, error)
	PurgeRule(ctx context.Context, id deployment.AutoScalingRuleID) (deployment.AutoScalingRule, error)
	PartialBulkUpdateRule(ctx context.Context, items []deployment.RuleUpdateItem) (query.Partial[deployment.AutoScalingRuleID, deployment.AutoScalingRule], error)
	BulkGetRule(ctx context.Context, ids []deployment.AutoScalingRuleID) (query.Partial[deployment.AutoScalingRuleID, deployment.AutoScalingRule], error)
	PartialBulkPurgeRule(ctx context.Context, ids []deployment.AutoScalingRuleID) (query.Partial[deployment.AutoScalingRuleID, deployment.AutoScalingRule], error)
}

// Groups is the replica groups and the replicas of a deployment.
type Groups interface {
	GetGroup(ctx context.Context, id deployment.ReplicaGroupID) (deployment.Group, error)
	SearchGroups(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.GroupFilter, deployment.GroupOrder]) (query.Result[deployment.Group], error)
	UpdateGroupWeight(ctx context.Context, id deployment.ReplicaGroupID, weight int32) (deployment.Group, error)
	GetReplica(ctx context.Context, id deployment.ReplicaID) (deployment.Replica, error)
	SearchReplicas(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]) (query.Result[deployment.Replica], error)
	AdminSearchReplicas(ctx context.Context, in deployment.Search[deployment.ReplicaFilter, deployment.ReplicaOrder]) (query.Result[deployment.Replica], error)
	BulkGetGroup(ctx context.Context, ids []deployment.ReplicaGroupID) (query.Partial[deployment.ReplicaGroupID, deployment.Group], error)
	BulkGetReplica(ctx context.Context, ids []deployment.ReplicaID) (query.Partial[deployment.ReplicaID, deployment.Replica], error)
	ListSessions(ctx context.Context, id entity.DeploymentID, in session.SearchInput) (query.Result[session.Session], error)
}

// Purger deletes a terminated deployment.
type Purger interface {
	Purge(ctx context.Context, id entity.DeploymentID) (deployment.Deployment, error)
}

// Terminator is the termination request of deployments.
type Terminator interface {
	Terminate(ctx context.Context, id entity.DeploymentID, in deployment.TerminateInput) (deployment.Deployment, error)
	PartialBulkTerminate(ctx context.Context, in deployment.BulkTerminateInput) (query.Partial[entity.DeploymentID, deployment.Deployment], error)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(deployment.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// ResourceGroup is the resource group a create writes in field. A zero id is not one left
// out, which a recipe fills, so it is invalid input.
func ResourceGroup(field string, id uuid.UUID) (entity.ResourceGroupID, error) {
	if id == uuid.Nil {
		return entity.ResourceGroupID{}, InvalidInput(errcode.Create, field+" is not a resource group")
	}
	return entity.NewID[entity.ResourceGroupKind](id), nil
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(deployment.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}

// Int32 converts an integer of a request to the int32 of the input; a value out of the int32
// range is invalid input of the field.
func Int32[T ~int | ~int32 | ~int64](op errcode.Operation, field string, v T) (int32, error) {
	if int64(v) < math.MinInt32 || int64(v) > math.MaxInt32 {
		return 0, InvalidInput(op, field+" is out of range")
	}
	return int32(v), nil
}

// Int32Ptr is Int32 of a value a request may leave out.
func Int32Ptr(op errcode.Operation, field string, v *int) (*int32, error) {
	if v == nil {
		return nil, nil
	}
	n, err := Int32(op, field, *v)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// RawJSON encodes a JSON value of a request; nil for none.
func RawJSON[T any](op errcode.Operation, field string, v *T) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(*v)
	if err != nil {
		return nil, InvalidInput(op, field+" is not JSON")
	}
	return raw, nil
}

// MountPermission is the mount permission of the name a request gives.
func MountPermission(op errcode.Operation, name string) (*string, error) {
	p, ok := deployment.MountPermissionOf(name)
	if !ok {
		return nil, InvalidInput(op, "the mount permission is read_only or read_write")
	}
	return &p, nil
}

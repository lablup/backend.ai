package deploymentapi

import (
	"context"
	"math"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the deployment the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Getter[entity.DeploymentID, deployment.Deployment]
	capability.Updater[entity.DeploymentID, deployment.UpdateInput, deployment.UpdateItem, deployment.Deployment]
	capability.GlobalOffsetSearcher[deployment.SearchInput, deployment.Deployment]
	Terminator
	Creator
	Scoped
	Agents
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
	SearchAgents(ctx context.Context, id entity.DeploymentID, in deployment.Search[deployment.AgentFilter, deployment.AgentOrder]) (query.Result[deployment.Agent], error)
}

// Terminator is the termination request of deployments.
type Terminator interface {
	Terminate(ctx context.Context, id entity.DeploymentID, in deployment.TerminateInput) (deployment.Deployment, error)
	PartialBulkTerminate(ctx context.Context, in deployment.BulkTerminateInput) (query.Partial[entity.DeploymentID, deployment.Deployment], error)
}

// UnsupportedFilter is the message of a filter field the search does not support yet.
func UnsupportedFilter(field string) string {
	return "the filter field " + field + " is not supported"
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(deployment.Type(), op, errcode.InvalidInput).WithMsg(msg)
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

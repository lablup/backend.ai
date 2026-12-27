// Package agentapi holds the operations of the agent and of its resources the REST handlers and
// the GraphQL resolvers call.
package agentapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Ops are the operations of the agent the API calls. The store methods document the permission
// and the failures of each. An agent is made by its report, so there is no create.
type Ops interface {
	capability.Getter[entity.AgentID, agent.Agent]
	capability.Updater[entity.AgentID, agent.UpdateInput, agent.UpdateItem, agent.Agent]
	capability.Purger[entity.AgentID, agent.Agent]
	capability.GlobalOffsetSearcher[agent.SearchInput, agent.Agent]
	capability.GlobalAggregator[agent.AggregateInput]
	// ScopedSearch searches the agents of the resource groups of the scope.
	ScopedSearch(ctx context.Context, scope agent.Scope, in agent.SearchInput) (query.Result[agent.Agent], error)
	// Move moves an agent to another resource group.
	Move(ctx context.Context, in agent.MoveInput) (agent.MoveResult, error)
	// ListUnderGroups reads one page of the agents under each resource group.
	ListUnderGroups(ctx context.Context, in agent.GroupListInput) ([]agent.GroupList, error)
	// SearchSessions reads one page of the sessions that have a current kernel on the agents.
	SearchSessions(ctx context.Context, agents []entity.AgentID, in session.SearchInput) (query.Result[session.Session], error)
	// SearchDevices reads one page of the devices of the node of an agent.
	SearchDevices(ctx context.Context, id entity.AgentID, in agent.NodeDeviceSearchInput) (query.Result[agent.NodeDevice], error)
	// BulkGetDevices reads devices of nodes by their own id under the READ of the agent of each.
	BulkGetDevices(ctx context.Context, ids []agent.NodeDeviceID) (query.Partial[agent.NodeDeviceID, agent.NodeDevice], error)
	// ListDeviceSessions reads one page of the sessions that used a device of the node of an
	// agent, under the READ of the agent.
	ListDeviceSessions(ctx context.Context, id entity.AgentID, device agent.NodeDeviceID, in session.SearchInput) (query.Result[session.Session], error)
	// PurgeImages records the request to delete images from the disk of an agent (a superadmin).
	PurgeImages(ctx context.Context, in agent.PurgeImagesInput) (agent.Agent, error)
	// InstalledAgents returns one page of the agents an image is installed on.
	InstalledAgents(ctx context.Context, image entity.ImageID, page query.Page) (query.Result[agent.Agent], error)
	// ResourceGlobalSearch searches the agent resources of every agent.
	ResourceGlobalSearch(ctx context.Context, in agent.ResourceSearchInput) (query.Result[agent.Resource], error)
	// ResourceScopedSearch searches the agent resources of the agents named.
	ResourceScopedSearch(ctx context.Context, in agent.ResourceScopedSearchInput) (query.Result[agent.Resource], error)
	// ResourceGlobalAggregate sums the agent resources of every agent.
	ResourceGlobalAggregate(ctx context.Context, in agent.ResourceAggregateInput) (query.AggregateResult, error)
	// ResourceScopedAggregates sums the agent resources of each scope.
	ResourceScopedAggregates(ctx context.Context, in agent.ScopedResourceAggregateInput) ([]agent.ScopedResourceAggregate, error)
}

// Stores are the stores the API of the agent calls.
type Stores struct {
	Agents Ops
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(agent.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(agent.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// The reasons of a filter, an order or a group the agent API does not take.
const (
	UnsupportedIncludeEmpty  = "includeEmpty of a group is not supported"
	UnsupportedResourceGroup = "grouping the agent resources by resource group is not supported"
)

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}

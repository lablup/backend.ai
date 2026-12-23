// Package datasourceapi holds what the REST handler and the GraphQL resolvers of the data
// sources share: the operations they call.
package datasourceapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the data sources the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Getter[datasourceentity.DataSourceID, datasource.DataSource]
	capability.GlobalOffsetSearcher[datasource.SearchInput, datasource.DataSource]
	PublicSearch(ctx context.Context, in datasource.PublicSearchInput) (query.Result[datasource.PublicDataSource], error)
	Create(ctx context.Context, in datasource.CreateInput) (datasource.DataSource, error)
	Update(ctx context.Context, id datasourceentity.DataSourceID, in datasource.UpdateInput) (datasource.DataSource, error)
	Purge(ctx context.Context, id datasourceentity.DataSourceID) (datasource.DataSource, error)
	Link(ctx context.Context, p datasource.AgentPair) (datasource.AgentLink, error)
	Unlink(ctx context.Context, p datasource.AgentPair) (datasource.AgentLink, error)
	PartialBulkLink(ctx context.Context, pairs []datasource.AgentPair) (query.Partial[datasource.AgentPair, datasource.AgentLink], error)
	PartialBulkUnlink(ctx context.Context, pairs []datasource.AgentPair) (query.Partial[datasource.AgentPair, datasource.AgentLink], error)
	SearchAgents(ctx context.Context, in datasource.AgentSearchInput) (query.Result[datasource.AgentLink], error)
	ListAgents(ctx context.Context, in datasource.AgentListInput) (query.Partial[datasourceentity.DataSourceID, datasource.AgentList], error)
	ListByAgents(ctx context.Context, agents []entity.AgentID) (query.Partial[entity.AgentID, datasource.AgentLinks], error)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(datasource.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is InvalidInput of a search.
func InvalidFilter(msg string) error { return InvalidInput(errcode.Search, msg) }

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}

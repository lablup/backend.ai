package datasourcesrest

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/datasourceapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/datasources/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops datasourceapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops datasourceapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminCreateDataSource creates a data source.
func (h *Handler) AdminCreateDataSource(ctx context.Context, req gen.AdminCreateDataSourceRequestObject) (gen.AdminCreateDataSourceResponseObject, error) {
	in, err := createInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateDataSource201JSONResponse(out), nil
}

// GetDataSource reads one data source.
func (h *Handler) GetDataSource(ctx context.Context, req gen.GetDataSourceRequestObject) (gen.GetDataSourceResponseObject, error) {
	v, err := h.ops.Get(ctx, sourceID(req.DataSourceId))
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.GetDataSource200JSONResponse(out), nil
}

// AdminSearchDataSources reads one page of data sources.
func (h *Handler) AdminSearchDataSources(ctx context.Context, req gen.AdminSearchDataSourcesRequestObject) (gen.AdminSearchDataSourcesResponseObject, error) {
	var in datasource.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.DataSourcePage{Items: make([]gen.DataSource, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		if out.Items[i], err = response(v); err != nil {
			return nil, err
		}
	}
	return gen.AdminSearchDataSources200JSONResponse(out), nil
}

// PublicSearchDataSources reads one page of data sources for any signed-in user.
func (h *Handler) PublicSearchDataSources(ctx context.Context, req gen.PublicSearchDataSourcesRequestObject) (gen.PublicSearchDataSourcesResponseObject, error) {
	var in datasource.PublicSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = publicFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.PublicDataSourcePage{Items: make([]gen.PublicDataSource, len(res.Items)), TotalCount: res.Total}
	for i, v := range res.Items {
		out.Items[i] = gen.PublicDataSource{Id: v.ID.UUID(), Name: v.Name, Signal: gen.DataSourceSignal(v.Signal), IsDefault: v.IsDefault}
	}
	return gen.PublicSearchDataSources200JSONResponse(out), nil
}

// UpdateDataSource changes the fields sent.
func (h *Handler) UpdateDataSource(ctx context.Context, req gen.UpdateDataSourceRequestObject) (gen.UpdateDataSourceResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, sourceID(req.DataSourceId), in)
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.UpdateDataSource200JSONResponse(out), nil
}

// PurgeDataSource deletes a data source.
func (h *Handler) PurgeDataSource(ctx context.Context, req gen.PurgeDataSourceRequestObject) (gen.PurgeDataSourceResponseObject, error) {
	v, err := h.ops.Purge(ctx, sourceID(req.DataSourceId))
	if err != nil {
		return nil, err
	}
	out, err := response(v)
	if err != nil {
		return nil, err
	}
	return gen.PurgeDataSource200JSONResponse(out), nil
}

// AdminSearchDataSourceAgents reads one page of the data source relations of agents.
func (h *Handler) AdminSearchDataSourceAgents(ctx context.Context, req gen.AdminSearchDataSourceAgentsRequestObject) (gen.AdminSearchDataSourceAgentsResponseObject, error) {
	var in datasource.AgentSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = agentFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.SearchAgents(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.DataSourceAgentPage{Items: make([]gen.DataSourceAgent, len(res.Items)), TotalCount: res.Total}
	for i, l := range res.Items {
		out.Items[i] = agentResponse(l)
	}
	return gen.AdminSearchDataSourceAgents200JSONResponse(out), nil
}

// LinkDataSourceAgent links an agent to a data source.
func (h *Handler) LinkDataSourceAgent(ctx context.Context, req gen.LinkDataSourceAgentRequestObject) (gen.LinkDataSourceAgentResponseObject, error) {
	l, err := h.ops.Link(ctx, pair(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.LinkDataSourceAgent200JSONResponse(agentResponse(l)), nil
}

// UnlinkDataSourceAgent unlinks an agent from a data source.
func (h *Handler) UnlinkDataSourceAgent(ctx context.Context, req gen.UnlinkDataSourceAgentRequestObject) (gen.UnlinkDataSourceAgentResponseObject, error) {
	l, err := h.ops.Unlink(ctx, pair(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UnlinkDataSourceAgent200JSONResponse(unlinkedResponse(l)), nil
}

// PartialBulkLinkDataSourceAgent links several pairs.
func (h *Handler) PartialBulkLinkDataSourceAgent(ctx context.Context, req gen.PartialBulkLinkDataSourceAgentRequestObject) (gen.PartialBulkLinkDataSourceAgentResponseObject, error) {
	res, err := h.ops.PartialBulkLink(ctx, pairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkLinkDataSourceAgentPayload{Successes: make([]gen.DataSourceAgent, len(res.Successes)), Failed: failures(res)}
	for i, l := range res.Successes {
		out.Successes[i] = agentResponse(l)
	}
	return gen.PartialBulkLinkDataSourceAgent200JSONResponse(out), nil
}

// PartialBulkUnlinkDataSourceAgent unlinks several pairs.
func (h *Handler) PartialBulkUnlinkDataSourceAgent(ctx context.Context, req gen.PartialBulkUnlinkDataSourceAgentRequestObject) (gen.PartialBulkUnlinkDataSourceAgentResponseObject, error) {
	res, err := h.ops.PartialBulkUnlink(ctx, pairs(req.Body.Items))
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkUnlinkDataSourceAgentPayload{Successes: make([]gen.UnlinkedDataSourceAgent, len(res.Successes)), Failed: failures(res)}
	for i, l := range res.Successes {
		out.Successes[i] = unlinkedResponse(l)
	}
	return gen.PartialBulkUnlinkDataSourceAgent200JSONResponse(out), nil
}

func sourceID(id openapi_types.UUID) datasourceentity.DataSourceID {
	return entity.NewID[datasourceentity.Kind](id)
}

func createInput(b gen.CreateDataSourceInput) (datasource.CreateInput, error) {
	in := datasource.CreateInput{Name: b.Name, Signal: datasource.Signal(b.Signal), Kind: b.Kind}
	if b.IsDefault != nil {
		in.IsDefault = *b.IsDefault
	}
	var err error
	if in.Config, err = json.Marshal(b.Config); err != nil {
		return in, datasourceapi.InvalidInput(errcode.Create, "config is not JSON")
	}
	if b.Secret != nil {
		if in.Secret, err = json.Marshal(*b.Secret); err != nil {
			return in, datasourceapi.InvalidInput(errcode.Create, "secret is not JSON")
		}
	}
	return in, nil
}

func updateInput(b gen.UpdateDataSourceInput) (datasource.UpdateInput, error) {
	in := datasource.UpdateInput{Name: b.Name, Secret: b.Secret, IsDefault: b.IsDefault}
	if b.Config != nil {
		var err error
		if in.Config, err = json.Marshal(*b.Config); err != nil {
			return in, datasourceapi.InvalidInput(errcode.Update, "config is not JSON")
		}
	}
	return in, nil
}

func response(v datasource.DataSource) (gen.DataSource, error) {
	out := gen.DataSource{
		Id: v.ID.UUID(), Name: v.Name, Signal: gen.DataSourceSignal(v.Signal), Kind: v.Kind,
		HasSecret: v.HasSecret, IsDefault: v.IsDefault, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if err := json.Unmarshal(v.Config.JSON(), &out.Config); err != nil {
		return gen.DataSource{}, errcode.NewEntity(datasource.Type(), errcode.Read, errcode.Internal).Wrap(err)
	}
	return out, nil
}

func agentResponse(l datasource.AgentLink) gen.DataSourceAgent {
	return gen.DataSourceAgent{DataSourceId: l.DataSourceID.UUID(), AgentId: l.AgentID.UUID(), Signal: gen.DataSourceSignal(l.Signal)}
}

func unlinkedResponse(l datasource.AgentLink) gen.UnlinkedDataSourceAgent {
	return gen.UnlinkedDataSourceAgent{DataSourceId: l.DataSourceID.UUID(), AgentId: l.AgentID.UUID(), Signal: gen.DataSourceSignal(l.Signal)}
}

func pair(b gen.DataSourceAgentPairInput) datasource.AgentPair {
	return datasource.AgentPair{DataSourceID: sourceID(b.DataSourceId), AgentID: entity.NewID[entity.AgentKind](b.AgentId)}
}

func pairs(items []gen.DataSourceAgentPairInput) []datasource.AgentPair {
	out := make([]datasource.AgentPair, len(items))
	for i, it := range items {
		out[i] = pair(it)
	}
	return out
}

func failures(res query.Partial[datasource.AgentPair, datasource.AgentLink]) []gen.DataSourceAgentFailure {
	out := make([]gen.DataSourceAgentFailure, len(res.Failed))
	for i, f := range res.Failed {
		out[i] = gen.DataSourceAgentFailure{DataSourceId: f.ID.DataSourceID.UUID(), AgentId: f.ID.AgentID.UUID(), Message: datasourceapi.FailureMessage(f.Err)}
	}
	return out
}

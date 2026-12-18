package networksrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/domainapi"
	"github.com/lablup/backend.ai/internal/api/networkapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/networks/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops networkapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops networkapi.Ops, v *validate.Validator) {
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

// allowedScope reads the allowed scope of a body. A value that is none of the scopes reaches the
// domain check, which rejects it.
func allowedScope(v *gen.NetworkAllowedScope) *network.AllowedScope {
	if v == nil {
		return nil
	}
	a := network.AllowedScope(*v)
	return &a
}

func networkID(id openapi_types.UUID) entity.NetworkID {
	return entity.NewID[entity.NetworkKind](id)
}

// CreateNetwork creates a network in a project. The worker makes it in the runtime.
func (h *Handler) CreateNetwork(ctx context.Context, req gen.CreateNetworkRequestObject) (gen.CreateNetworkResponseObject, error) {
	b := req.Body
	n, err := h.ops.Create(ctx, network.CreateInput{ProjectID: entity.NewID[entity.ProjectKind](b.ProjectId), Name: b.Name, ResourceGroupID: resourceGroupRef(b.ResourceGroupId), AllowedScope: allowedScope(b.AllowedScope)})
	if err != nil {
		return nil, err
	}
	return gen.CreateNetwork202JSONResponse(response(n)), nil
}

// GetNetwork reads a network.
func (h *Handler) GetNetwork(ctx context.Context, req gen.GetNetworkRequestObject) (gen.GetNetworkResponseObject, error) {
	n, err := h.ops.Get(ctx, networkID(req.NetworkId))
	if err != nil {
		return nil, err
	}
	return gen.GetNetwork200JSONResponse(response(n)), nil
}

// UpdateNetwork changes the name and the allowed scope of a network.
func (h *Handler) UpdateNetwork(ctx context.Context, req gen.UpdateNetworkRequestObject) (gen.UpdateNetworkResponseObject, error) {
	n, err := h.ops.Update(ctx, networkID(req.NetworkId), network.UpdateInput{Name: req.Body.Name, AllowedScope: allowedScope(req.Body.AllowedScope)})
	if err != nil {
		return nil, err
	}
	return gen.UpdateNetwork200JSONResponse(response(n)), nil
}

// PurgeNetwork requests the permanent deletion of a network.
func (h *Handler) PurgeNetwork(ctx context.Context, req gen.PurgeNetworkRequestObject) (gen.PurgeNetworkResponseObject, error) {
	n, err := h.ops.Purge(ctx, networkID(req.NetworkId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeNetwork202JSONResponse(response(n)), nil
}

// PartialBulkPurgeNetwork requests the permanent deletion of several networks, each answered
// for separately.
func (h *Handler) PartialBulkPurgeNetwork(ctx context.Context, req gen.PartialBulkPurgeNetworkRequestObject) (gen.PartialBulkPurgeNetworkResponseObject, error) {
	ids := make([]entity.NetworkID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = networkID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeNetwork202JSONResponse(payload(res)), nil
}

// AdminSearchNetworks reads one page of the networks of every project.
func (h *Handler) AdminSearchNetworks(ctx context.Context, req gen.AdminSearchNetworksRequestObject) (gen.AdminSearchNetworksResponseObject, error) {
	var in network.SearchInput
	if b := req.Body; b != nil {
		var err error
		in, err = searchInput(b.Limit, b.Offset, b.OrderBy, func() (network.Filter, error) {
			if b.Filter == nil {
				return network.Filter{}, nil
			}
			return adminFilter(*b.Filter)
		})
		if err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchNetworks200JSONResponse(page(res)), nil
}

// ScopedSearchNetworks reads one page of the networks of domains and projects.
func (h *Handler) ScopedSearchNetworks(ctx context.Context, req gen.ScopedSearchNetworksRequestObject) (gen.ScopedSearchNetworksResponseObject, error) {
	b := req.Body
	scopes, err := networkapi.Scopes(runtimeIDs(network.DomainScope, b.Scope.DomainIds), runtimeIDs(network.ProjectScope, b.Scope.ProjectIds))
	if err != nil {
		return nil, err
	}
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, func() (network.Filter, error) {
		if b.Filter == nil {
			return network.Filter{}, nil
		}
		return scopedFilter(*b.Filter)
	})
	if err != nil {
		return nil, err
	}
	res, err := h.ops.ScopedSearch(ctx, scopes, in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchNetworks200JSONResponse(page(res)), nil
}

// runtimeIDs turns a list of ids of a scope kind into the ids the scopes carry.
func runtimeIDs[K entity.Kind](scope func(entity.ID[K]) network.Scope, ids *[]openapi_types.UUID) []entity.RuntimeID {
	if ids == nil {
		return nil
	}
	out := make([]entity.RuntimeID, len(*ids))
	for i, id := range *ids {
		out[i] = scope(entity.NewID[K](id)).Runtime()
	}
	return out
}

func searchInput(limit, offset *int, order *[]gen.NetworkOrderBy, filter func() (network.Filter, error)) (network.SearchInput, error) {
	var in network.SearchInput
	var err error
	if in.Page, err = (pageinput.Args{Limit: limit, Offset: offset}).Page(); err != nil {
		return in, err
	}
	if in.Filter, err = filter(); err != nil {
		return in, err
	}
	if order != nil {
		if in.Order, err = orders(*order); err != nil {
			return in, err
		}
	}
	return in, nil
}

func response(n network.Network) gen.Network {
	out := gen.Network{
		Id: n.ID.UUID(), Name: n.Name, Driver: n.Driver, AllowedScope: gen.NetworkAllowedScope(n.AllowedScope), ProjectId: n.ProjectID.UUID(), DomainId: n.DomainID.UUID(),
		State: gen.NetworkState(n.State), CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt,
	}
	if n.DesiredState != network.NoRequest {
		d := gen.NetworkDesiredState(n.DesiredState)
		out.DesiredState = &d
	}
	return out
}

func page(res query.Result[network.Network]) gen.NetworkPage {
	out := gen.NetworkPage{Items: make([]gen.Network, 0, len(res.Items)), TotalCount: res.Total}
	for _, n := range res.Items {
		out.Items = append(out.Items, response(n))
	}
	return out
}

func payload(res query.Partial[entity.NetworkID, network.Network]) gen.PartialBulkNetworkPayload {
	out := gen.PartialBulkNetworkPayload{
		Successes: make([]gen.Network, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, n := range res.Successes {
		out.Successes = append(out.Successes, response(n))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: domainapi.FailureMessage(f.Err)})
	}
	return out
}

func orders(keys []gen.NetworkOrderBy) ([]query.Order[network.OrderField], error) {
	out := make([]query.Order[network.OrderField], 0, len(keys))
	add := func(d *gen.OrderDirection, f network.OrderField) error {
		if d == nil {
			return nil
		}
		dir, err := restfilter.Direction(invalid, *d)
		if err != nil {
			return err
		}
		out = append(out, query.Order[network.OrderField]{Field: f, Direction: dir})
		return nil
	}
	for _, k := range keys {
		if err := add(k.Name, network.OrderName); err != nil {
			return nil, err
		}
		if err := add(k.CreatedAt, network.OrderCreatedAt); err != nil {
			return nil, err
		}
		if err := add(k.UpdatedAt, network.OrderUpdatedAt); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func resourceGroupRef(id *openapi_types.UUID) *entity.ResourceGroupID {
	if id == nil {
		return nil
	}
	g := entity.NewID[entity.ResourceGroupKind](*id)
	return &g
}

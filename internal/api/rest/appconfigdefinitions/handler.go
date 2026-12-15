package appconfigdefinitionsrest

import (
	"context"
	"fmt"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/appconfigapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/appconfigdefinitions/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops appconfigapi.DefinitionOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops appconfigapi.DefinitionOps, v *validate.Validator) {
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

// AdminCreateAppConfigDefinition creates a definition.
func (h *Handler) AdminCreateAppConfigDefinition(ctx context.Context, req gen.AdminCreateAppConfigDefinitionRequestObject) (gen.AdminCreateAppConfigDefinitionResponseObject, error) {
	d, err := h.ops.Create(ctx, appconfig.DefinitionCreateInput{Name: req.Body.Name})
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateAppConfigDefinition201JSONResponse(response(d)), nil
}

// GetAppConfigDefinition reads one definition.
func (h *Handler) GetAppConfigDefinition(ctx context.Context, req gen.GetAppConfigDefinitionRequestObject) (gen.GetAppConfigDefinitionResponseObject, error) {
	d, err := h.ops.Get(ctx, definitionID(req.AppConfigDefinitionId))
	if err != nil {
		return nil, err
	}
	return gen.GetAppConfigDefinition200JSONResponse(response(d)), nil
}

// AdminSearchAppConfigDefinitions reads one page of definitions.
func (h *Handler) AdminSearchAppConfigDefinitions(ctx context.Context, req gen.AdminSearchAppConfigDefinitionsRequestObject) (gen.AdminSearchAppConfigDefinitionsResponseObject, error) {
	var in appconfig.DefinitionSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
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
	out := gen.AppConfigDefinitionPage{Items: make([]gen.AppConfigDefinition, 0, len(res.Items)), TotalCount: res.Total}
	for _, d := range res.Items {
		out.Items = append(out.Items, response(d))
	}
	return gen.AdminSearchAppConfigDefinitions200JSONResponse(out), nil
}

// PurgeAppConfigDefinition deletes a definition with its fragments and allow list items.
func (h *Handler) PurgeAppConfigDefinition(ctx context.Context, req gen.PurgeAppConfigDefinitionRequestObject) (gen.PurgeAppConfigDefinitionResponseObject, error) {
	d, err := h.ops.Purge(ctx, definitionID(req.AppConfigDefinitionId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeAppConfigDefinition200JSONResponse(response(d)), nil
}

// PartialBulkPurgeAppConfigDefinition deletes each definition of the ids.
func (h *Handler) PartialBulkPurgeAppConfigDefinition(ctx context.Context, req gen.PartialBulkPurgeAppConfigDefinitionRequestObject) (gen.PartialBulkPurgeAppConfigDefinitionResponseObject, error) {
	ids := make([]entity.AppConfigDefinitionID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = definitionID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeAppConfigDefinition200JSONResponse(payload(res)), nil
}

func definitionID(id openapi_types.UUID) entity.AppConfigDefinitionID {
	return entity.NewID[entity.AppConfigDefinitionKind](id)
}

func response(d appconfig.Definition) gen.AppConfigDefinition {
	return gen.AppConfigDefinition{Id: d.ID.UUID(), Name: d.Name, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
}

func payload(res query.Partial[entity.AppConfigDefinitionID, appconfig.Definition]) gen.PartialBulkAppConfigDefinitionPayload {
	out := gen.PartialBulkAppConfigDefinitionPayload{
		Successes: make([]gen.AppConfigDefinition, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, d := range res.Successes {
		out.Successes = append(out.Successes, response(d))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: appconfigapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.AppConfigDefinitionOrderBy) ([]query.Order[appconfig.DefinitionOrderField], error) {
	out := make([]query.Order[appconfig.DefinitionOrderField], 0, len(keys))
	for _, k := range keys {
		var field appconfig.DefinitionOrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = appconfig.DefinitionOrderCreatedAt, *k.CreatedAt
		case k.Name != nil:
			field, dir = appconfig.DefinitionOrderName, *k.Name
		default:
			continue
		}
		d, err := direction(dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[appconfig.DefinitionOrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func direction(dir gen.OrderDirection) (query.Direction, error) {
	switch dir {
	case gen.Asc:
		return query.Asc, nil
	case gen.Desc:
		return query.Desc, nil
	}
	return query.Asc, appconfigapi.InvalidFilter(appconfig.DefinitionType(), fmt.Sprintf("%q is not an order direction", string(dir)))
}

func globalFilter(f gen.AdminAppConfigDefinitionFilter) (appconfig.DefinitionFilter, error) {
	if f.Labels != nil {
		return appconfig.DefinitionFilter{}, appconfigapi.InvalidFilter(appconfig.DefinitionType(), appconfigapi.UnsupportedLabels)
	}
	var out appconfig.DefinitionFilter
	var err error
	if out.Name, err = stringFilter(f.Name); err != nil {
		return out, err
	}
	out.EntityID = uuidFilter(f.Id)
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	if out.Not, err = nested(f.NOT); err != nil {
		return out, err
	}
	return out, nil
}

func nested(list *[]gen.AdminAppConfigDefinitionFilter) ([]appconfig.DefinitionFilter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]appconfig.DefinitionFilter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func uuidFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	if f == nil {
		return nil
	}
	out := &query.UUIDFilter{Equals: f.Equals, NotEquals: f.NotEquals}
	if f.In != nil {
		out.In = *f.In
	}
	if f.NotIn != nil {
		out.NotIn = *f.NotIn
	}
	return out
}

func timeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	if f == nil {
		return nil
	}
	return &query.TimeFilter{Before: f.Before, After: f.After, Equals: f.Equals, NotEquals: f.NotEquals}
}

// stringFilter converts a string filter. The list operators have no counterpart in
// query.StringFilter, so a request that sets one is rejected rather than ignored.
func stringFilter(f *gen.StringFilter) (*query.StringFilter, error) {
	if f == nil {
		return nil, nil
	}
	if f.In != nil || f.NotIn != nil || f.IIn != nil || f.INotIn != nil {
		return nil, appconfigapi.InvalidFilter(appconfig.DefinitionType(), appconfigapi.UnsupportedStringOperators)
	}
	return &query.StringFilter{
		Equals: f.Equals, Contains: f.Contains, StartsWith: f.StartsWith, EndsWith: f.EndsWith,
		NotEquals: f.NotEquals, NotContains: f.NotContains, NotStartsWith: f.NotStartsWith, NotEndsWith: f.NotEndsWith,
		IEquals: f.IEquals, IContains: f.IContains, IStartsWith: f.IStartsWith, IEndsWith: f.IEndsWith,
		INotEquals: f.INotEquals, INotContains: f.INotContains, INotStartsWith: f.INotStartsWith, INotEndsWith: f.INotEndsWith,
	}, nil
}

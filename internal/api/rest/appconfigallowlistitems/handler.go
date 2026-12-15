package appconfigallowlistitemsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/appconfigapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/appconfigallowlistitems/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops appconfigapi.AllowListItemOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops appconfigapi.AllowListItemOps, v *validate.Validator) {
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

// AdminCreateAppConfigAllowListItem creates an item.
func (h *Handler) AdminCreateAppConfigAllowListItem(ctx context.Context, req gen.AdminCreateAppConfigAllowListItemRequestObject) (gen.AdminCreateAppConfigAllowListItemResponseObject, error) {
	in := appconfig.AllowListItemCreateInput{
		DefinitionID: definitionID(req.Body.DefinitionId),
		ScopeType:    appconfigapi.ScopeTypeFromAPI(string(req.Body.ScopeType)),
	}
	if req.Body.Rank != nil {
		rank, err := appconfigapi.Rank(appconfig.AllowListItemType(), errcode.Create, *req.Body.Rank)
		if err != nil {
			return nil, err
		}
		in.Rank = &rank
	}
	it, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateAppConfigAllowListItem201JSONResponse(response(it)), nil
}

// GetAppConfigAllowListItem reads one item.
func (h *Handler) GetAppConfigAllowListItem(ctx context.Context, req gen.GetAppConfigAllowListItemRequestObject) (gen.GetAppConfigAllowListItemResponseObject, error) {
	it, err := h.ops.Get(ctx, itemID(req.AppConfigAllowListItemId))
	if err != nil {
		return nil, err
	}
	return gen.GetAppConfigAllowListItem200JSONResponse(response(it)), nil
}

// UpdateAppConfigAllowListItem changes the rank of an item.
func (h *Handler) UpdateAppConfigAllowListItem(ctx context.Context, req gen.UpdateAppConfigAllowListItemRequestObject) (gen.UpdateAppConfigAllowListItemResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	it, err := h.ops.Update(ctx, itemID(req.AppConfigAllowListItemId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateAppConfigAllowListItem200JSONResponse(response(it)), nil
}

// PartialBulkUpdateAppConfigAllowListItem updates each item.
func (h *Handler) PartialBulkUpdateAppConfigAllowListItem(ctx context.Context, req gen.PartialBulkUpdateAppConfigAllowListItemRequestObject) (gen.PartialBulkUpdateAppConfigAllowListItemResponseObject, error) {
	items := make([]appconfig.AllowListItemUpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = appconfig.AllowListItemUpdateItem{ID: itemID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateAppConfigAllowListItem200JSONResponse(payload(res)), nil
}

// PurgeAppConfigAllowListItem deletes an item with the fragments of its scope type.
func (h *Handler) PurgeAppConfigAllowListItem(ctx context.Context, req gen.PurgeAppConfigAllowListItemRequestObject) (gen.PurgeAppConfigAllowListItemResponseObject, error) {
	it, err := h.ops.Purge(ctx, itemID(req.AppConfigAllowListItemId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeAppConfigAllowListItem200JSONResponse(response(it)), nil
}

// PartialBulkPurgeAppConfigAllowListItem deletes each item of the ids.
func (h *Handler) PartialBulkPurgeAppConfigAllowListItem(ctx context.Context, req gen.PartialBulkPurgeAppConfigAllowListItemRequestObject) (gen.PartialBulkPurgeAppConfigAllowListItemResponseObject, error) {
	ids := make([]entity.AppConfigAllowListItemID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = itemID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeAppConfigAllowListItem200JSONResponse(payload(res)), nil
}

// AdminSearchAppConfigAllowListItems reads one page of items.
func (h *Handler) AdminSearchAppConfigAllowListItems(ctx context.Context, req gen.AdminSearchAppConfigAllowListItemsRequestObject) (gen.AdminSearchAppConfigAllowListItemsResponseObject, error) {
	var in appconfig.AllowListItemSearchInput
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
	out := gen.AppConfigAllowListItemPage{Items: make([]gen.AppConfigAllowListItem, 0, len(res.Items)), TotalCount: res.Total}
	for _, it := range res.Items {
		out.Items = append(out.Items, response(it))
	}
	return gen.AdminSearchAppConfigAllowListItems200JSONResponse(out), nil
}

func itemID(id openapi_types.UUID) entity.AppConfigAllowListItemID {
	return entity.NewID[entity.AppConfigAllowListItemKind](id)
}

func definitionID(id openapi_types.UUID) entity.AppConfigDefinitionID {
	return entity.NewID[entity.AppConfigDefinitionKind](id)
}

func updateInput(b gen.UpdateAppConfigAllowListItemInput) (appconfig.AllowListItemUpdateInput, error) {
	rank, err := appconfigapi.Rank(appconfig.AllowListItemType(), errcode.Update, b.Rank)
	if err != nil {
		return appconfig.AllowListItemUpdateInput{}, err
	}
	return appconfig.AllowListItemUpdateInput{Rank: patch.Set(rank)}, nil
}

func response(it appconfig.AllowListItem) gen.AppConfigAllowListItem {
	return gen.AppConfigAllowListItem{
		Id: it.ID.UUID(), DefinitionId: it.DefinitionID.UUID(), ScopeType: gen.AppConfigScopeType(it.ScopeType),
		Rank: int(it.Rank), CreatedAt: it.CreatedAt, UpdatedAt: it.UpdatedAt,
	}
}

func payload(res query.Partial[entity.AppConfigAllowListItemID, appconfig.AllowListItem]) gen.PartialBulkAppConfigAllowListItemPayload {
	out := gen.PartialBulkAppConfigAllowListItemPayload{
		Successes: make([]gen.AppConfigAllowListItem, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, it := range res.Successes {
		out.Successes = append(out.Successes, response(it))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: appconfigapi.FailureMessage(f.Err)})
	}
	return out
}

func orders(keys []gen.AppConfigAllowListItemOrderBy) ([]query.Order[appconfig.AllowListItemOrderField], error) {
	out := make([]query.Order[appconfig.AllowListItemOrderField], 0, len(keys))
	for _, k := range keys {
		if k.CreatedAt == nil {
			continue
		}
		d, err := restfilter.Direction(invalid, *k.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[appconfig.AllowListItemOrderField]{Field: appconfig.AllowListItemOrderCreatedAt, Direction: d})
	}
	return out, nil
}

func globalFilter(f gen.AdminAppConfigAllowListItemFilter) (appconfig.AllowListItemFilter, error) {
	if f.Labels != nil {
		return appconfig.AllowListItemFilter{}, appconfigapi.InvalidFilter(appconfig.AllowListItemType(), appconfigapi.UnsupportedLabels)
	}
	var out appconfig.AllowListItemFilter
	out.EntityID, out.DefinitionID = restfilter.UUID((*restfilter.UUIDInput)(f.Id)), restfilter.UUID((*restfilter.UUIDInput)(f.DefinitionId))
	out.CreatedAt, out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	var err error
	if out.ScopeType, err = restfilter.EnumFilter[gen.AppConfigScopeType, appconfig.ScopeType](invalid, (*restfilter.EnumInput[gen.AppConfigScopeType])(f.ScopeType)); err != nil {
		return out, err
	}
	out.Rank = restfilter.Int((*restfilter.IntInput)(f.Rank))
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

func nested(list *[]gen.AdminAppConfigAllowListItemFilter) ([]appconfig.AllowListItemFilter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]appconfig.AllowListItemFilter, len(*list))
	for i, f := range *list {
		c, err := globalFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func invalid(msg string) error { return appconfigapi.InvalidFilter(appconfig.AllowListItemType(), msg) }

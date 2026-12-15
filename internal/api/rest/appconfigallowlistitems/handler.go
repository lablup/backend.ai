package appconfigallowlistitemsrest

import (
	"context"
	"fmt"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/appconfigapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/appconfigallowlistitems/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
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
		var d query.Direction
		switch *k.CreatedAt {
		case gen.Asc:
			d = query.Asc
		case gen.Desc:
			d = query.Desc
		default:
			return nil, appconfigapi.InvalidFilter(appconfig.AllowListItemType(), fmt.Sprintf("%q is not an order direction", string(*k.CreatedAt)))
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
	t := appconfig.AllowListItemType()
	out.EntityID, out.DefinitionID = uuidFilter(f.Id), uuidFilter(f.DefinitionId)
	out.CreatedAt, out.UpdatedAt = timeFilter(f.CreatedAt), timeFilter(f.UpdatedAt)
	if s := f.ScopeType; s != nil {
		out.ScopeType = scopeFilter(*s)
	}
	if r := f.Rank; r != nil {
		if r.GreaterThan != nil || r.GreaterThanOrEqual != nil || r.LessThan != nil || r.LessThanOrEqual != nil {
			return out, appconfigapi.InvalidFilter(t, appconfigapi.UnsupportedRankOperators)
		}
		rank := &appconfig.RankFilter{}
		if r.Equals != nil {
			v, err := appconfigapi.Rank(t, errcode.Search, *r.Equals)
			if err != nil {
				return out, err
			}
			rank.Equals = &v
		}
		if r.NotEquals != nil {
			v, err := appconfigapi.Rank(t, errcode.Search, *r.NotEquals)
			if err != nil {
				return out, err
			}
			rank.NotEquals = &v
		}
		out.Rank = rank
	}
	var err error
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

func scopeFilter(f gen.AppConfigScopeTypeEnumFilter) *query.EnumFilter[appconfig.ScopeType] {
	one := func(v *gen.AppConfigScopeType) *appconfig.ScopeType {
		if v == nil {
			return nil
		}
		t := appconfigapi.ScopeTypeFromAPI(string(*v))
		return &t
	}
	many := func(vs *[]gen.AppConfigScopeType) []appconfig.ScopeType {
		if vs == nil {
			return nil
		}
		out := make([]appconfig.ScopeType, len(*vs))
		for i, v := range *vs {
			out[i] = appconfigapi.ScopeTypeFromAPI(string(v))
		}
		return out
	}
	return &query.EnumFilter[appconfig.ScopeType]{Equals: one(f.Equals), NotEquals: one(f.NotEquals), In: many(f.In), NotIn: many(f.NotIn)}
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

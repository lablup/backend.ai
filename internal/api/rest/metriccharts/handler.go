package metricchartsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/metricchartapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/metriccharts/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricchart"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops metricchartapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops metricchartapi.Ops, v *validate.Validator) {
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

// CreateMetricChart makes a chart of a user.
func (h *Handler) CreateMetricChart(ctx context.Context, req gen.CreateMetricChartRequestObject) (gen.CreateMetricChartResponseObject, error) {
	b := req.Body
	c, err := h.ops.Create(ctx, metricchart.CreateInput{
		UserID: entity.NewID[entity.UserKind](b.UserId), TargetType: metricchart.TargetType(b.TargetType), TargetID: b.TargetId,
		Source: metricchart.Source(b.Source), Name: b.Name, Query: b.Query, Unit: b.Unit, Rank: b.Rank,
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateMetricChart201JSONResponse(response(c)), nil
}

// CreateMyMetricChart makes a chart of the caller.
func (h *Handler) CreateMyMetricChart(ctx context.Context, req gen.CreateMyMetricChartRequestObject) (gen.CreateMyMetricChartResponseObject, error) {
	b := req.Body
	c, err := h.ops.CreateMy(ctx, metricchart.CreateInput{
		TargetType: metricchart.TargetType(b.TargetType), TargetID: b.TargetId, Source: metricchart.Source(b.Source),
		Name: b.Name, Query: b.Query, Unit: b.Unit, Rank: b.Rank,
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateMyMetricChart201JSONResponse(response(c)), nil
}

// GetMetricChart reads one chart.
func (h *Handler) GetMetricChart(ctx context.Context, req gen.GetMetricChartRequestObject) (gen.GetMetricChartResponseObject, error) {
	c, err := h.ops.Get(ctx, chartID(req.MetricChartId))
	if err != nil {
		return nil, err
	}
	return gen.GetMetricChart200JSONResponse(response(c)), nil
}

// UpdateMetricChart changes a chart.
func (h *Handler) UpdateMetricChart(ctx context.Context, req gen.UpdateMetricChartRequestObject) (gen.UpdateMetricChartResponseObject, error) {
	c, err := h.ops.Update(ctx, chartID(req.MetricChartId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateMetricChart200JSONResponse(response(c)), nil
}

func updateInput(b gen.UpdateMetricChartInput) metricchart.UpdateInput {
	in := metricchart.UpdateInput{TargetID: b.TargetId, Unit: b.Unit}
	if b.TargetType != nil {
		in.TargetType = patch.Set(metricchart.TargetType(*b.TargetType))
	}
	if b.Source != nil {
		in.Source = patch.Set(metricchart.Source(*b.Source))
	}
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	if b.Query != nil {
		in.Query = patch.Set(*b.Query)
	}
	if b.Rank != nil {
		in.Rank = patch.Set(*b.Rank)
	}
	return in
}

// PurgeMetricChart deletes a chart.
func (h *Handler) PurgeMetricChart(ctx context.Context, req gen.PurgeMetricChartRequestObject) (gen.PurgeMetricChartResponseObject, error) {
	c, err := h.ops.Purge(ctx, chartID(req.MetricChartId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeMetricChart200JSONResponse(response(c)), nil
}

// PartialBulkPurgeMetricChart deletes each chart of the ids.
func (h *Handler) PartialBulkPurgeMetricChart(ctx context.Context, req gen.PartialBulkPurgeMetricChartRequestObject) (gen.PartialBulkPurgeMetricChartResponseObject, error) {
	ids := make([]metricchart.ID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = chartID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkMetricChartPayload{
		Successes: make([]gen.MetricChart, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, c := range res.Successes {
		out.Successes = append(out.Successes, response(c))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: metricchartapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkPurgeMetricChart200JSONResponse(out), nil
}

// ScopedSearchMetricCharts reads one page of the charts of the users of the scope.
func (h *Handler) ScopedSearchMetricCharts(ctx context.Context, req gen.ScopedSearchMetricChartsRequestObject) (gen.ScopedSearchMetricChartsResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter)
	if err != nil {
		return nil, err
	}
	users := make([]entity.UserID, len(b.Scope.UserIds))
	for i, id := range b.Scope.UserIds {
		users[i] = entity.NewID[entity.UserKind](id)
	}
	res, err := h.ops.ScopedSearch(ctx, metricchart.ScopedSearchInput{UserIDs: users, SearchInput: in})
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchMetricCharts200JSONResponse(page(res)), nil
}

// MySearchMetricCharts reads one page of the charts of the caller.
func (h *Handler) MySearchMetricCharts(ctx context.Context, req gen.MySearchMetricChartsRequestObject) (gen.MySearchMetricChartsResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy, b.Filter)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchMetricCharts200JSONResponse(page(res)), nil
}

func chartID(id openapi_types.UUID) metricchart.ID { return entity.NewFieldID[metricchart.Kind](id) }

func searchInput(limit, offset *int, order *[]gen.MetricChartOrderBy, filter *gen.ScopedMetricChartFilter) (metricchart.SearchInput, error) {
	var in metricchart.SearchInput
	var err error
	if in.Page, err = (pageinput.Args{Limit: limit, Offset: offset}).Page(); err != nil {
		return in, err
	}
	if filter != nil {
		if in.Filter, err = scopedFilter(*filter); err != nil {
			return in, err
		}
	}
	if order != nil {
		if in.Order, err = orders(*order); err != nil {
			return in, err
		}
	}
	return in, nil
}

func response(c metricchart.Chart) gen.MetricChart {
	return gen.MetricChart{
		Id: c.ID.UUID(), UserId: c.UserID.UUID(), TargetType: gen.MetricChartTargetType(c.TargetType), TargetId: c.TargetID,
		Source: gen.MetricChartSource(c.Source), Name: c.Name, Query: c.Query, Unit: c.Unit, Rank: int(c.Rank),
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func page(res query.Result[metricchart.Chart]) gen.MetricChartPage {
	out := gen.MetricChartPage{Items: make([]gen.MetricChart, 0, len(res.Items)), TotalCount: res.Total}
	for _, c := range res.Items {
		out.Items = append(out.Items, response(c))
	}
	return out
}

func orders(keys []gen.MetricChartOrderBy) ([]query.Order[metricchart.OrderField], error) {
	out := make([]query.Order[metricchart.OrderField], 0, len(keys))
	for _, k := range keys {
		var field metricchart.OrderField
		var dir gen.OrderDirection
		switch {
		case k.Rank != nil:
			field, dir = metricchart.OrderRank, *k.Rank
		case k.Name != nil:
			field, dir = metricchart.OrderName, *k.Name
		case k.CreatedAt != nil:
			field, dir = metricchart.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = metricchart.OrderUpdatedAt, *k.UpdatedAt
		default:
			continue
		}
		d, err := restfilter.Direction(metricchartapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[metricchart.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func scopedFilter(f gen.ScopedMetricChartFilter) (metricchart.Filter, error) {
	out := metricchart.Filter{
		FieldID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), UserID: restfilter.UUID((*restfilter.UUIDInput)(f.UserId)),
		TargetID: restfilter.UUID((*restfilter.UUIDInput)(f.TargetId)), Name: restfilter.String((*restfilter.StringInput)(f.Name)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
		UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
	}
	var err error
	out.TargetType, err = restfilter.EnumFilter[gen.MetricChartTargetType, metricchart.TargetType](metricchartapi.InvalidFilter,
		(*restfilter.EnumInput[gen.MetricChartTargetType])(f.TargetType))
	if err != nil {
		return out, err
	}
	out.Source, err = restfilter.EnumFilter[gen.MetricChartSource, metricchart.Source](metricchartapi.InvalidFilter,
		(*restfilter.EnumInput[gen.MetricChartSource])(f.Source))
	if err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT)
	return out, err
}

func nested(list *[]gen.ScopedMetricChartFilter) ([]metricchart.Filter, error) {
	if list == nil || len(*list) == 0 {
		return nil, nil
	}
	out := make([]metricchart.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

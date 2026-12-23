package sessionmetricsrest

import (
	"context"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/sessionmetrics/gen"
	"github.com/lablup/backend.ai/internal/api/sessionmetricapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	runner sessionmetricapi.Runner
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, runner sessionmetricapi.Runner, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{runner: runner},
		[]gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
			RequestErrorHandlerFunc:  problem.RequestError,
			ResponseErrorHandlerFunc: problem.ResponseError,
		})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// ScopedQuerySessionMetric runs a query over one scope.
func (h *Handler) ScopedQuerySessionMetric(ctx context.Context, req gen.ScopedQuerySessionMetricRequestObject) (gen.ScopedQuerySessionMetricResponseObject, error) {
	b := req.Body
	scope, err := scopeOf(b.Scope)
	if err != nil {
		return nil, err
	}
	res, err := h.runner.ScopedQuery(ctx, scope, input(queryBody{b.Query, b.Time, b.TimeRange, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.ScopedQuerySessionMetric200JSONResponse(response(res)), nil
}

// AdminQuerySessionMetric runs a query over the whole system.
func (h *Handler) AdminQuerySessionMetric(ctx context.Context, req gen.AdminQuerySessionMetricRequestObject) (gen.AdminQuerySessionMetricResponseObject, error) {
	b := req.Body
	res, err := h.runner.AdminQuery(ctx, input(queryBody{b.Query, b.Time, b.TimeRange, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.AdminQuerySessionMetric200JSONResponse(response(res)), nil
}

// scopeOf reads the scope of a body, which the validator requires.
func scopeOf(s *gen.SessionMetricScope) (sessionmetric.Scope, error) {
	var ids sessionmetricapi.ScopeIDs
	if s != nil {
		ids = sessionmetricapi.ScopeIDs{
			Session: s.SessionId, Deployment: s.DeploymentId, User: s.UserId, Project: s.ProjectId,
			Domain: s.DomainId, Agent: s.AgentId, ResourceGroup: s.ResourceGroupId,
		}
	}
	return ids.Scope()
}

// queryBody are the fields both bodies share.
type queryBody struct {
	query      string
	time       *time.Time
	timeRange  *gen.SessionMetricTimeRangeInput
	dataSource *openapi_types.UUID
}

func input(b queryBody) sessionmetric.Input {
	out := sessionmetric.Input{Query: b.query, Time: b.time}
	if r := b.timeRange; r != nil {
		out.Range = &metric.TimeRange{Start: r.Start, End: r.End, Step: r.Step}
	}
	out.DataSource = sourceID(b.dataSource)
	return out
}

func response(r metric.Result) gen.SessionMetricResult {
	out := gen.SessionMetricResult{Status: r.Status, ResultType: r.ResultType, Result: make([]gen.SessionMetricSeries, len(r.Result))}
	for i, s := range r.Result {
		series := gen.SessionMetricSeries{Metric: make([]gen.SessionMetricLabel, len(s.Metric)), Values: make([]gen.SessionMetricValue, len(s.Values))}
		for j, l := range s.Metric {
			series.Metric[j] = gen.SessionMetricLabel{Key: l.Key, Value: l.Value}
		}
		for j, p := range s.Values {
			series.Values[j] = gen.SessionMetricValue{Timestamp: p.Timestamp, Value: p.Value}
		}
		out.Result[i] = series
	}
	return out
}

// AdminListSessionMetricNames lists the metric names of the whole system.
func (h *Handler) AdminListSessionMetricNames(ctx context.Context, req gen.AdminListSessionMetricNamesRequestObject) (gen.AdminListSessionMetricNamesResponseObject, error) {
	b := req.Body
	names, err := h.runner.AdminNames(ctx, valuesInput(valuesBody{b.Start, b.End, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.AdminListSessionMetricNames200JSONResponse{Names: names}, nil
}

// ScopedListSessionMetricNames lists the metric names of one scope.
func (h *Handler) ScopedListSessionMetricNames(ctx context.Context, req gen.ScopedListSessionMetricNamesRequestObject) (gen.ScopedListSessionMetricNamesResponseObject, error) {
	b := req.Body
	scope, err := scopeOf(b.Scope)
	if err != nil {
		return nil, err
	}
	names, err := h.runner.ScopedNames(ctx, scope, valuesInput(valuesBody{b.Start, b.End, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.ScopedListSessionMetricNames200JSONResponse{Names: names}, nil
}

// AdminListSessionMetricLabelValues lists the values of a label over the whole system.
func (h *Handler) AdminListSessionMetricLabelValues(ctx context.Context, req gen.AdminListSessionMetricLabelValuesRequestObject) (gen.AdminListSessionMetricLabelValuesResponseObject, error) {
	b := req.Body
	values, err := h.runner.AdminLabelValues(ctx, b.Label, valuesInput(valuesBody{b.Start, b.End, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.AdminListSessionMetricLabelValues200JSONResponse{Values: values}, nil
}

// ScopedListSessionMetricLabelValues lists the values of a label in one scope.
func (h *Handler) ScopedListSessionMetricLabelValues(ctx context.Context, req gen.ScopedListSessionMetricLabelValuesRequestObject) (gen.ScopedListSessionMetricLabelValuesResponseObject, error) {
	b := req.Body
	scope, err := scopeOf(b.Scope)
	if err != nil {
		return nil, err
	}
	values, err := h.runner.ScopedLabelValues(ctx, scope, b.Label, valuesInput(valuesBody{b.Start, b.End, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.ScopedListSessionMetricLabelValues200JSONResponse{Values: values}, nil
}

// valuesBody are the fields the bodies of the lists share.
type valuesBody struct {
	start, end *time.Time
	dataSource *openapi_types.UUID
}

func valuesInput(b valuesBody) metric.ValuesInput {
	return metric.ValuesInput{Start: b.start, End: b.end, DataSource: sourceID(b.dataSource)}
}

func sourceID(id *openapi_types.UUID) *datasourceentity.DataSourceID {
	if id == nil {
		return nil
	}
	out := entity.NewID[datasourceentity.Kind](*id)
	return &out
}

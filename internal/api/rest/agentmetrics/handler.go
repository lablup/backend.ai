package agentmetricsrest

import (
	"context"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/agentmetricapi"
	"github.com/lablup/backend.ai/internal/api/rest/agentmetrics/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/agentmetric"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/metric"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	runner agentmetricapi.Runner
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, runner agentmetricapi.Runner, v *validate.Validator) {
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

// ScopedQueryAgentMetric runs a query over one scope.
func (h *Handler) ScopedQueryAgentMetric(ctx context.Context, req gen.ScopedQueryAgentMetricRequestObject) (gen.ScopedQueryAgentMetricResponseObject, error) {
	b := req.Body
	scope, err := scopeOf(b.Scope)
	if err != nil {
		return nil, err
	}
	res, err := h.runner.ScopedQuery(ctx, scope, input(queryBody{b.Query, b.Time, b.TimeRange, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.ScopedQueryAgentMetric200JSONResponse(response(res)), nil
}

// AdminQueryAgentMetric runs a query over the whole system.
func (h *Handler) AdminQueryAgentMetric(ctx context.Context, req gen.AdminQueryAgentMetricRequestObject) (gen.AdminQueryAgentMetricResponseObject, error) {
	b := req.Body
	res, err := h.runner.AdminQuery(ctx, input(queryBody{b.Query, b.Time, b.TimeRange, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.AdminQueryAgentMetric200JSONResponse(response(res)), nil
}

// scopeOf reads the scope of a body, which the validator requires.
func scopeOf(s *gen.AgentMetricScope) (agentmetric.Scope, error) {
	var ids agentmetricapi.ScopeIDs
	if s != nil {
		ids = agentmetricapi.ScopeIDs{Agent: s.AgentId, ResourceGroup: s.ResourceGroupId}
	}
	return ids.Scope()
}

// queryBody are the fields both bodies share.
type queryBody struct {
	query      string
	time       *time.Time
	timeRange  *gen.AgentMetricTimeRangeInput
	dataSource *openapi_types.UUID
}

func input(b queryBody) metric.Input {
	out := metric.Input{Query: b.query, Time: b.time}
	if r := b.timeRange; r != nil {
		out.Range = &metric.TimeRange{Start: r.Start, End: r.End, Step: r.Step}
	}
	out.DataSource = sourceID(b.dataSource)
	return out
}

func response(r metric.Result) gen.AgentMetricResult {
	out := gen.AgentMetricResult{Status: r.Status, ResultType: r.ResultType, Result: make([]gen.AgentMetricSeries, len(r.Result))}
	for i, s := range r.Result {
		series := gen.AgentMetricSeries{Metric: make([]gen.AgentMetricLabel, len(s.Metric)), Values: make([]gen.AgentMetricValue, len(s.Values))}
		for j, l := range s.Metric {
			series.Metric[j] = gen.AgentMetricLabel{Key: l.Key, Value: l.Value}
		}
		for j, p := range s.Values {
			series.Values[j] = gen.AgentMetricValue{Timestamp: p.Timestamp, Value: p.Value}
		}
		out.Result[i] = series
	}
	return out
}

// AdminListAgentMetricNames lists the metric names of the whole system.
func (h *Handler) AdminListAgentMetricNames(ctx context.Context, req gen.AdminListAgentMetricNamesRequestObject) (gen.AdminListAgentMetricNamesResponseObject, error) {
	b := req.Body
	names, err := h.runner.AdminNames(ctx, valuesInput(valuesBody{b.Start, b.End, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.AdminListAgentMetricNames200JSONResponse{Names: names}, nil
}

// ScopedListAgentMetricNames lists the metric names of one scope.
func (h *Handler) ScopedListAgentMetricNames(ctx context.Context, req gen.ScopedListAgentMetricNamesRequestObject) (gen.ScopedListAgentMetricNamesResponseObject, error) {
	b := req.Body
	scope, err := scopeOf(b.Scope)
	if err != nil {
		return nil, err
	}
	names, err := h.runner.ScopedNames(ctx, scope, valuesInput(valuesBody{b.Start, b.End, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.ScopedListAgentMetricNames200JSONResponse{Names: names}, nil
}

// AdminListAgentMetricLabelValues lists the values of a label over the whole system.
func (h *Handler) AdminListAgentMetricLabelValues(ctx context.Context, req gen.AdminListAgentMetricLabelValuesRequestObject) (gen.AdminListAgentMetricLabelValuesResponseObject, error) {
	b := req.Body
	values, err := h.runner.AdminLabelValues(ctx, b.Label, valuesInput(valuesBody{b.Start, b.End, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.AdminListAgentMetricLabelValues200JSONResponse{Values: values}, nil
}

// ScopedListAgentMetricLabelValues lists the values of a label in one scope.
func (h *Handler) ScopedListAgentMetricLabelValues(ctx context.Context, req gen.ScopedListAgentMetricLabelValuesRequestObject) (gen.ScopedListAgentMetricLabelValuesResponseObject, error) {
	b := req.Body
	scope, err := scopeOf(b.Scope)
	if err != nil {
		return nil, err
	}
	values, err := h.runner.ScopedLabelValues(ctx, scope, b.Label, valuesInput(valuesBody{b.Start, b.End, b.DataSourceId}))
	if err != nil {
		return nil, err
	}
	return gen.ScopedListAgentMetricLabelValues200JSONResponse{Values: values}, nil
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

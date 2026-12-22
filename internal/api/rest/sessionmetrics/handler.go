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
	var ids sessionmetricapi.ScopeIDs
	if s := b.Scope; s != nil {
		ids = sessionmetricapi.ScopeIDs{
			Session: s.SessionId, Deployment: s.DeploymentId, User: s.UserId, Project: s.ProjectId,
			Domain: s.DomainId, Agent: s.AgentId, ResourceGroup: s.ResourceGroupId,
		}
	}
	scope, err := ids.Scope()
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
	if b.dataSource != nil {
		id := entity.NewID[datasourceentity.Kind](*b.dataSource)
		out.DataSource = &id
	}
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

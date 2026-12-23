package resolver

import (
	"time"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/sessionmetricapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
)

// sessionMetricResolvers is the part of the Resolver the session metric queries read.
type sessionMetricResolvers struct {
	// SessionMetrics runs the queries of session metrics.
	SessionMetrics sessionmetricapi.Runner
}

func (*sessionMetricResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}

// UseSessionMetrics gives the resolver the Runner of the session metric queries.
func (r *Resolver) UseSessionMetrics(run sessionmetricapi.Runner) { r.SessionMetrics = run }

func sessionMetricInput(in gen.SessionMetricQueryInput) sessionmetric.Input {
	out := sessionmetric.Input{Query: in.Query, Time: in.Time, DataSource: sessionMetricSource(in.DataSourceID)}
	if r := in.TimeRange; r != nil {
		out.Range = &metric.TimeRange{Start: r.Start, End: r.End, Step: r.Step}
	}
	return out
}

func sessionMetricSource(id *uuid.UUID) *datasourceentity.DataSourceID {
	if id == nil {
		return nil
	}
	out := entity.NewID[datasourceentity.Kind](*id)
	return &out
}

func sessionMetricResultNode(r metric.Result) *gen.SessionMetricResult {
	out := &gen.SessionMetricResult{Status: r.Status, ResultType: r.ResultType, Result: make([]*gen.SessionMetricSeries, len(r.Result))}
	for i, s := range r.Result {
		series := &gen.SessionMetricSeries{Metric: make([]*gen.SessionMetricLabel, len(s.Metric)), Values: make([]*gen.SessionMetricValue, len(s.Values))}
		for j, l := range s.Metric {
			series.Metric[j] = &gen.SessionMetricLabel{Key: l.Key, Value: l.Value}
		}
		for j, p := range s.Values {
			series.Values[j] = &gen.SessionMetricValue{Timestamp: p.Timestamp, Value: p.Value}
		}
		out.Result[i] = series
	}
	return out
}

func metricValuesInput(start, end *time.Time, source *uuid.UUID) metric.ValuesInput {
	return metric.ValuesInput{Start: start, End: end, DataSource: sessionMetricSource(source)}
}

func sessionMetricScope(s gen.SessionMetricScope) (sessionmetric.Scope, error) {
	return sessionmetricapi.ScopeIDs{
		Session: s.SessionID, Deployment: s.DeploymentID, User: s.UserID, Project: s.ProjectID,
		Domain: s.DomainID, Agent: s.AgentID, ResourceGroup: s.ResourceGroupID,
	}.Scope()
}

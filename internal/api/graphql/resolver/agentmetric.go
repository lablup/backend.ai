package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/agentmetricapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/agentmetric"
	"github.com/lablup/backend.ai/internal/domain/metric"
)

// agentMetricResolvers is the part of the Resolver the node metric queries read.
type agentMetricResolvers struct {
	// AgentMetrics runs the queries of node metrics.
	AgentMetrics agentmetricapi.Runner
}

func (*agentMetricResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}

// UseAgentMetrics gives the resolver the Runner of the node metric queries.
func (r *Resolver) UseAgentMetrics(run agentmetricapi.Runner) { r.AgentMetrics = run }

func agentMetricScope(s gen.AgentMetricScope) (agentmetric.Scope, error) {
	return agentmetricapi.ScopeIDs{Agent: s.AgentID, ResourceGroup: s.ResourceGroupID}.Scope()
}

func agentMetricInput(in gen.AgentMetricQueryInput) metric.Input {
	out := metric.Input{Query: in.Query, Time: in.Time, DataSource: sessionMetricSource(in.DataSourceID)}
	if r := in.TimeRange; r != nil {
		out.Range = &metric.TimeRange{Start: r.Start, End: r.End, Step: r.Step}
	}
	return out
}

func agentMetricResultNode(r metric.Result) *gen.AgentMetricResult {
	out := &gen.AgentMetricResult{Status: r.Status, ResultType: r.ResultType, Result: make([]*gen.AgentMetricSeries, len(r.Result))}
	for i, s := range r.Result {
		series := &gen.AgentMetricSeries{Metric: make([]*gen.AgentMetricLabel, len(s.Metric)), Values: make([]*gen.AgentMetricValue, len(s.Values))}
		for j, l := range s.Metric {
			series.Metric[j] = &gen.AgentMetricLabel{Key: l.Key, Value: l.Value}
		}
		for j, p := range s.Values {
			series.Values[j] = &gen.AgentMetricValue{Timestamp: p.Timestamp, Value: p.Value}
		}
		out.Result[i] = series
	}
	return out
}

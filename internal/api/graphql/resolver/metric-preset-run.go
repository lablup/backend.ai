package resolver

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/metricpresetapi"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// metricPresetScope reads the one id the scope holds. A scope with none or several is
// InvalidInput.
func metricPresetScope(s gen.MetricPresetScope) (metricpreset.Scope, error) {
	candidates := []struct {
		kind metricpreset.ScopeKind
		id   *uuid.UUID
	}{
		{metricpreset.ScopeSession, s.SessionID}, {metricpreset.ScopeDeployment, s.DeploymentID},
		{metricpreset.ScopeUser, s.UserID}, {metricpreset.ScopeProject, s.ProjectID},
		{metricpreset.ScopeDomain, s.DomainID}, {metricpreset.ScopeAgent, s.AgentID},
		{metricpreset.ScopeResourceGroup, s.ResourceGroupID},
	}
	var out metricpreset.Scope
	set := 0
	for _, c := range candidates {
		if c.id != nil {
			out = metricpreset.Scope{Kind: c.kind, ID: *c.id}
			set++
		}
	}
	if set != 1 {
		return metricpreset.Scope{}, metricpresetapi.InvalidInput(errcode.Read, "the scope names exactly one entity")
	}
	return out, nil
}

// metricPresetRunInput converts the input of a run. A nil input is a run with no filter, no
// group and no range.
func metricPresetRunInput(in *gen.ExecuteMetricPresetInput) metricpreset.ExecuteInput {
	if in == nil {
		return metricpreset.ExecuteInput{}
	}
	out := metricpreset.ExecuteInput{GroupLabels: in.GroupLabels, TimeWindow: in.TimeWindow}
	if r := in.TimeRange; r != nil {
		out.TimeRange = &metric.TimeRange{Start: r.Start, End: r.End, Step: r.Step}
	}
	for _, f := range in.FilterLabels {
		out.FilterLabels = append(out.FilterLabels, metric.LabelFilter{Key: f.Key, Value: f.Value})
	}
	return out
}

func metricPresetResultNode(r metric.Result) *gen.MetricPresetResult {
	out := &gen.MetricPresetResult{Status: r.Status, ResultType: r.ResultType, Result: make([]*gen.MetricPresetSeries, len(r.Result))}
	for i, s := range r.Result {
		series := &gen.MetricPresetSeries{Metric: make([]*gen.MetricPresetLabel, len(s.Metric)), Values: make([]*gen.MetricPresetValue, len(s.Values))}
		for j, l := range s.Metric {
			series.Metric[j] = &gen.MetricPresetLabel{Key: l.Key, Value: l.Value}
		}
		for j, p := range s.Values {
			series.Values[j] = &gen.MetricPresetValue{Timestamp: p.Timestamp, Value: p.Value}
		}
		out.Result[i] = series
	}
	return out
}

package metricpresetsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/metricpresetapi"
	"github.com/lablup/backend.ai/internal/api/rest/metricpresets/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// ScopedExecuteMetricPreset runs a metric preset for one scope.
func (h *Handler) ScopedExecuteMetricPreset(ctx context.Context, req gen.ScopedExecuteMetricPresetRequestObject) (gen.ScopedExecuteMetricPresetResponseObject, error) {
	b := req.Body
	scope, err := scopeOf(b.Scope)
	if err != nil {
		return nil, err
	}
	in := executeInput(b.TimeRange, b.FilterLabels, b.GroupLabels, b.TimeWindow)
	res, err := h.runner.ScopedExecute(ctx, presetID(req.MetricPresetId), scope, in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedExecuteMetricPreset200JSONResponse(resultResponse(res)), nil
}

// AdminExecuteMetricPreset runs a metric preset over the whole system.
func (h *Handler) AdminExecuteMetricPreset(ctx context.Context, req gen.AdminExecuteMetricPresetRequestObject) (gen.AdminExecuteMetricPresetResponseObject, error) {
	var in metricpreset.ExecuteInput
	if b := req.Body; b != nil {
		in = executeInput(b.TimeRange, b.FilterLabels, b.GroupLabels, b.TimeWindow)
	}
	res, err := h.runner.AdminExecute(ctx, presetID(req.MetricPresetId), in)
	if err != nil {
		return nil, err
	}
	return gen.AdminExecuteMetricPreset200JSONResponse(resultResponse(res)), nil
}

// AdminPreviewMetricPreset runs a template that is not stored over the whole system.
func (h *Handler) AdminPreviewMetricPreset(ctx context.Context, req gen.AdminPreviewMetricPresetRequestObject) (gen.AdminPreviewMetricPresetResponseObject, error) {
	b := req.Body
	run := executeInput(b.TimeRange, b.FilterLabels, b.GroupLabels, b.TimeWindow)
	res, err := h.runner.AdminPreview(ctx, metricpreset.PreviewInput{QueryTemplate: b.QueryTemplate, Run: run})
	if err != nil {
		return nil, err
	}
	return gen.AdminPreviewMetricPreset200JSONResponse(resultResponse(res)), nil
}

// scopeOf reads the one id the scope holds. A scope with none or several is InvalidInput.
func scopeOf(s *gen.MetricPresetScope) (metricpreset.Scope, error) {
	if s == nil {
		return metricpreset.Scope{}, metricpresetapi.InvalidInput(errcode.Read, "the scope is required")
	}
	candidates := []struct {
		kind metricpreset.ScopeKind
		id   *uuid.UUID
	}{
		{metricpreset.ScopeSession, s.SessionId}, {metricpreset.ScopeDeployment, s.DeploymentId},
		{metricpreset.ScopeUser, s.UserId}, {metricpreset.ScopeProject, s.ProjectId},
		{metricpreset.ScopeDomain, s.DomainId}, {metricpreset.ScopeAgent, s.AgentId},
		{metricpreset.ScopeResourceGroup, s.ResourceGroupId},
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

func executeInput(rng *gen.MetricPresetTimeRangeInput, filter *[]gen.MetricPresetLabelInput, group *[]string, window *string) metricpreset.ExecuteInput {
	in := metricpreset.ExecuteInput{TimeWindow: window}
	if rng != nil {
		in.TimeRange = &metric.TimeRange{Start: rng.Start, End: rng.End, Step: rng.Step}
	}
	if filter != nil {
		for _, f := range *filter {
			in.FilterLabels = append(in.FilterLabels, metric.LabelFilter{Key: f.Key, Value: f.Value})
		}
	}
	if group != nil {
		in.GroupLabels = *group
	}
	return in
}

func resultResponse(r metric.Result) gen.MetricPresetResult {
	out := gen.MetricPresetResult{Status: r.Status, ResultType: r.ResultType, Result: make([]gen.MetricPresetSeries, len(r.Result))}
	for i, s := range r.Result {
		series := gen.MetricPresetSeries{Metric: make([]gen.MetricPresetLabel, len(s.Metric)), Values: make([]gen.MetricPresetValue, len(s.Values))}
		for j, l := range s.Metric {
			series.Metric[j] = gen.MetricPresetLabel{Key: l.Key, Value: l.Value}
		}
		for j, p := range s.Values {
			series.Values[j] = gen.MetricPresetValue{Timestamp: p.Timestamp, Value: p.Value}
		}
		out.Result[i] = series
	}
	return out
}

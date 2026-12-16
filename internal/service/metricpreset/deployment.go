package metricpresetservice

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// DeploymentMetrics reads the value of a metric preset for one deployment, for the auto scaling
// rules of the worker. It runs no decision of the acting user: the worker acts for the system.
// Build it with NewDeploymentMetrics.
type DeploymentMetrics struct {
	metrics MetricStore
	clock   Clock
	window  string
}

// NewDeploymentMetrics returns the DeploymentMetrics that queries metrics.
func NewDeploymentMetrics(metrics MetricStore, o Options) (*DeploymentMetrics, error) {
	if metrics == nil {
		return nil, errors.New("deployment metrics: the metric store is required")
	}
	if o.DefaultWindow == "" {
		o.DefaultWindow = DefaultWindow
	}
	if o.Clock == nil {
		o.Clock = systemClock{}
	}
	return &DeploymentMetrics{metrics: metrics, clock: o.Clock, window: o.DefaultWindow}, nil
}

// Value runs the preset with the label of the deployment on every series selector and returns
// the first value of the first series. It returns false when the answer has no series, no
// point, or a value that is not a finite number. A preset the deployment scope does not serve
// (no target type, or a node preset) and a failure of the metric store are errors.
func (d *DeploymentMetrics) Value(ctx context.Context, preset metricpreset.MetricPreset, id entity.DeploymentID) (float64, bool, error) {
	scope := metricpreset.Scope{Kind: metricpreset.ScopeDeployment, ID: id.UUID()}
	access, err := preset.ScopedAccess(scope)
	if err != nil {
		return 0, false, err
	}
	pl, err := preset.PlanRun(access, metricpreset.ExecuteInput{}, d.window)
	if err != nil {
		return 0, false, err
	}
	expr, err := Restrict(pl.Expr, pl.Matchers)
	if err != nil {
		return 0, false, err
	}
	res, err := d.metrics.Instant(ctx, expr, d.clock.Now())
	if err != nil {
		return 0, false, err
	}
	for _, series := range res.Result {
		if len(series.Values) == 0 {
			continue
		}
		raw := series.Values[0].Value
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return 0, false, fmt.Errorf("the value %q of the metric is not a number: %w", raw, err)
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false, nil
		}
		return v, true, nil
	}
	return 0, false, nil
}

package metricpresetservice

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
)

// unreadableReason is the reason of a failure whose error is not an errcode.Error.
const unreadableReason = "the metric of the rule could not be read"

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
// the first value of the first series. It has no value when the answer has no series, no point,
// or a value that is not a finite number. A preset the deployment scope does not serve (no
// target type, or a node preset), a failure of the metric store and a value that is not a number
// are failures; the reason of a failure is the message of the error, with no cause.
func (d *DeploymentMetrics) Value(ctx context.Context, preset metricpreset.MetricPreset, id entity.DeploymentID) deployment.MetricReading {
	value, found, err := d.read(ctx, preset, id)
	if err != nil {
		return deployment.MetricReading{Failure: failureOf(err)}
	}
	return deployment.MetricReading{Value: value, Found: found}
}

// MaxReasonLength is the longest reason of a failure; a longer message is cut. The message of
// a refused query holds the text of the metric store.
const MaxReasonLength = 256

// failureOf is the failure of an error of a read. The cause is kept for the log and left out of
// the reason, as it can name the address of the metric store. The reason is the message of the
// errcode.Error; an error of another type has none and gets unreadableReason.
func failureOf(err error) *deployment.MetricFailure {
	f := &deployment.MetricFailure{Reason: unreadableReason, Err: err}
	e, _ := err.(*errcode.Error)
	if down, ok := err.(*metricpreset.StoreDownError); ok {
		e, f.StoreDown = down.Err, true
	}
	if e != nil && e.Msg != "" {
		f.Reason = cutReason(strings.Map(dropControl, e.Msg))
	}
	return f
}

// dropControl removes a control character (NUL included): the reason is stored as text.
func dropControl(r rune) rune {
	if unicode.IsControl(r) {
		return -1
	}
	return r
}

func cutReason(s string) string {
	if len(s) <= MaxReasonLength {
		return s
	}
	return strings.ToValidUTF8(s[:MaxReasonLength], "")
}

func (d *DeploymentMetrics) read(ctx context.Context, preset metricpreset.MetricPreset, id entity.DeploymentID) (float64, bool, error) {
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
			return 0, false, invalid(fmt.Sprintf("the value %q of the metric is not a number", raw))
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false, nil
		}
		return v, true, nil
	}
	return 0, false, nil
}

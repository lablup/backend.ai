package metricpresetservice_test

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/metric"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	metricpresetservice "github.com/lablup/backend.ai/internal/service/metricpreset"
	"github.com/lablup/backend.ai/internal/service/metricpreset/metricpresettest"
)

func sessionPreset() metricpreset.MetricPreset {
	target := metricpreset.TargetSession
	return metricpreset.MetricPreset{QueryTemplate: `avg(utilization)`, TargetType: &target}
}

func series(values ...string) metric.Result {
	var out metric.Result
	for _, v := range values {
		out.Result = append(out.Result, metric.Series{Values: []metric.Point{{Value: v}}})
	}
	return out
}

func newDeploymentMetrics(t *testing.T, store metricpresetservice.MetricStore) *metricpresetservice.DeploymentMetrics {
	t.Helper()
	m, err := metricpresetservice.NewDeploymentMetrics(store, metricpresetservice.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func newDeploymentID() entity.DeploymentID {
	return entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
}

func TestDeploymentMetricsQueriesTheDeploymentAndReturnsTheFirstValue(t *testing.T) {
	store := &metricpresettest.Fake{Result: series("42.5", "7")}
	id := newDeploymentID()
	got := newDeploymentMetrics(t, store).Value(t.Context(), sessionPreset(), id)
	if got.Failure != nil || !got.Found || got.Value != 42.5 {
		t.Fatalf("Value = %+v; want 42.5 found", got)
	}
	calls := store.Calls()
	if len(calls) != 1 || !strings.Contains(calls[0].Expr, `backendai_deployment_id="`+id.UUID().String()+`"`) {
		t.Fatalf("the query does not select the deployment: %+v", calls)
	}
}

func TestDeploymentMetricsHasNoValueForAnEmptyOrNotFiniteAnswer(t *testing.T) {
	for name, res := range map[string]metric.Result{
		"no series": {},
		"no point":  {Result: []metric.Series{{}}},
		"NaN":       series("NaN"),
		"infinite":  series("+Inf"),
	} {
		t.Run(name, func(t *testing.T) {
			got := newDeploymentMetrics(t, &metricpresettest.Fake{Result: res}).Value(t.Context(), sessionPreset(), newDeploymentID())
			if got.Failure != nil || got.Found {
				t.Fatalf("Value = %+v; want no value and no failure", got)
			}
		})
	}
}

func TestDeploymentMetricsFailsForAStoreFailureAndAPresetItCannotRun(t *testing.T) {
	id := newDeploymentID()
	if got := newDeploymentMetrics(t, &metricpresettest.Fake{Err: errors.New("down")}).Value(t.Context(), sessionPreset(), id); got.Failure == nil {
		t.Fatal("a metric store failure is not a failure")
	}
	if got := newDeploymentMetrics(t, &metricpresettest.Fake{Result: series("1")}).Value(t.Context(), presetWithoutTarget(), id); got.Failure == nil || got.Failure.StoreDown {
		t.Fatalf("a preset with no target type: %+v, want a failure that is not the store's", got.Failure)
	}
	if got := newDeploymentMetrics(t, &metricpresettest.Fake{Result: series("abc")}).Value(t.Context(), sessionPreset(), id); got.Failure == nil || got.Failure.StoreDown {
		t.Fatalf("a value that is not a number: %+v, want a failure that is not the store's", got.Failure)
	}
}

func presetWithoutTarget() metricpreset.MetricPreset {
	return metricpreset.MetricPreset{QueryTemplate: `avg(utilization)`}
}

func TestTheReasonOfAFailureHasNoCause(t *testing.T) {
	cause := errors.New(`Post "http://127.0.0.1:9090/api/v1/query": dial tcp 127.0.0.1:9090: connect: connection refused`)
	broken := errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.BadGateway).WithMsg("the metric store answer cannot be read").Wrap(cause)
	got := newDeploymentMetrics(t, &metricpresettest.Fake{Err: broken}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if got.Failure == nil || got.Failure.Reason != "the metric store answer cannot be read" || got.Failure.StoreDown || !errors.Is(got.Failure.Err, cause) {
		t.Fatalf("failure = %+v", got.Failure)
	}
	plain := newDeploymentMetrics(t, &metricpresettest.Fake{Err: cause}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if plain.Failure == nil || strings.Contains(plain.Failure.Reason, "127.0.0.1") {
		t.Fatalf("failure of a plain error = %+v", plain.Failure)
	}
}

func TestNoMetricStoreIsAStoreFailure(t *testing.T) {
	got := newDeploymentMetrics(t, &metricpresettest.Fake{Err: metricpreset.StoreNotConfigured()}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if got.Failure == nil || !got.Failure.StoreDown || got.Failure.Reason != "the metric store is not configured" {
		t.Fatalf("failure = %+v", got.Failure)
	}
}

func TestTheReasonIsCutAtACharacterAndHasNoControlCharacter(t *testing.T) {
	long := strings.Repeat("x", metricpresetservice.MaxReasonLength-1) + "\u20ac"
	err := errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.InvalidInput).WithMsg(long)
	got := newDeploymentMetrics(t, &metricpresettest.Fake{Err: err}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if got.Failure == nil || !utf8.ValidString(got.Failure.Reason) || len(got.Failure.Reason) > metricpresetservice.MaxReasonLength {
		t.Fatalf("reason = %+v", got.Failure)
	}
	ctl := errcode.NewEntity(metricpreset.Type(), errcode.Read, errcode.InvalidInput).WithMsg("a\x00b\nc")
	got = newDeploymentMetrics(t, &metricpresettest.Fake{Err: ctl}).Value(t.Context(), sessionPreset(), newDeploymentID())
	if got.Failure == nil || got.Failure.Reason != "abc" {
		t.Fatalf("reason = %+v", got.Failure)
	}
}

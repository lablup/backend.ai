package fairsharemachine_test

import (
	"testing"
	"time"

	fairsharemachine "github.com/lablup/backend.ai/internal/worker/machines/fairshare"
)

func TestCompleteTakesTheDefaults(t *testing.T) {
	o, err := fairsharemachine.Options{}.CompleteObserve()
	if err != nil || o.Interval != fairsharemachine.DefaultObserveInterval || o.Batch != fairsharemachine.DefaultBatch {
		t.Errorf("CompleteObserve() = %+v, %v, want the defaults", o, err)
	}
	c, err := fairsharemachine.Options{}.CompleteCalculate()
	if err != nil || c.Interval != fairsharemachine.DefaultCalculateInterval {
		t.Errorf("CompleteCalculate() = %+v, %v, want the default interval", c, err)
	}
}

func TestCompleteChecksTheInterval(t *testing.T) {
	for _, d := range []time.Duration{-time.Second, time.Second, 25 * time.Hour} {
		if _, err := (fairsharemachine.Options{Interval: d}).CompleteObserve(); err == nil {
			t.Errorf("CompleteObserve() with %s error = nil, want an error", d)
		}
		if _, err := (fairsharemachine.Options{Interval: d}).CompleteCalculate(); err == nil {
			t.Errorf("CompleteCalculate() with %s error = nil, want an error", d)
		}
	}
}

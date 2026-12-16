package deployment_test

import (
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

func TestParseRollingDefaults(t *testing.T) {
	s, err := deployment.ParseRolling([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.MaxSurge.Surge(3); got != 2 {
		t.Fatalf("surge of 3 replicas = %d, want 2 (half, rounded up)", got)
	}
	if got := s.MaxUnavailable.Unavailable(3); got != 0 {
		t.Fatalf("unavailable of 3 replicas = %d, want 0", got)
	}
}

func TestParseRollingCountsAndPercents(t *testing.T) {
	s, err := deployment.ParseRolling([]byte(`{"max_surge":{"count":3},"max_unavailable":{"percent":0.5}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.MaxSurge.Surge(10); got != 3 {
		t.Fatalf("surge = %d, want 3", got)
	}
	if got := s.MaxUnavailable.Unavailable(5); got != 2 {
		t.Fatalf("unavailable = %d, want 2 (rounded down)", got)
	}
}

func TestParseBlueGreenAndCanary(t *testing.T) {
	bg, err := deployment.ParseBlueGreen([]byte(`{"auto_promote":true,"promote_delay_seconds":30}`))
	if err != nil {
		t.Fatal(err)
	}
	if !bg.AutoPromote || bg.PromoteDelay != 30*time.Second {
		t.Fatalf("blue_green = %+v", bg)
	}
	canary, err := deployment.ParseCanary(nil)
	if err != nil {
		t.Fatal(err)
	}
	if canary.StepWeight != 20 || canary.StepInterval != 0 {
		t.Fatalf("canary defaults = %+v", canary)
	}
}

func TestParseSettingsRejectsAnInvalidDocument(t *testing.T) {
	if _, err := deployment.ParseCanary([]byte(`[1]`)); err == nil {
		t.Fatal("a settings document that is not an object was parsed")
	}
}

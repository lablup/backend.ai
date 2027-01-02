package deployment_test

import (
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

func TestGroupNumberAndSteps(t *testing.T) {
	t.Parallel()
	rolling := deployment.GroupCounts{Primary: true, Strategy: deployment.StrategyRolling, Replicas: 3, DesiredCurrent: 1}
	if got := rolling.Number(); got != 3 {
		t.Errorf("number of the rolling primary group = %d, want 3", got)
	}
	blueGreen := deployment.GroupCounts{Primary: true, Strategy: "blue_green", Replicas: 3, DesiredCurrent: 2}
	if got := blueGreen.Number(); got != 3 {
		t.Errorf("number with no target group = %d, want 3", got)
	}
	blueGreen.Replacing = true
	if got := blueGreen.Number(); got != 2 {
		t.Errorf("number during a replacement = %d, want 2", got)
	}
	other := deployment.GroupCounts{Strategy: deployment.StrategyRolling, Replicas: 3, DesiredCurrent: 1, DesiredTarget: 1}
	if got := other.Number(); got != 2 {
		t.Errorf("number of another group = %d, want 2", got)
	}
	steps, err := deployment.StepsOf(deployment.StrategyRolling, []byte(`{"max_surge":{"count":0},"max_unavailable":{"count":0}}`), 3)
	if err != nil {
		t.Fatal(err)
	}
	if steps.MaxSurge != 0 || steps.MaxUnavailable != 1 {
		t.Errorf("steps with both zero = %+v, want an unavailable one", steps)
	}
}

func TestAppliedGroupDue(t *testing.T) {
	t.Parallel()
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	applied := &deployment.AppliedGroup{Replicas: 2, At: at}
	want := deployment.AppliedGroup{Replicas: 2, At: at.Add(time.Second)}
	if applied.Due(want, time.Minute) {
		t.Error("the same content is due before the recheck")
	}
	want.Replicas = 3
	if applied.Rescales(want, false) || !applied.Rescales(want, true) {
		t.Error("a number that goes up is set while the content waits alone")
	}
	want.Replicas = 1
	if !applied.Rescales(want, false) || !applied.Rescales(want, true) {
		t.Error("a number that goes down is not set")
	}
	if (*deployment.AppliedGroup)(nil).Rescales(want, true) {
		t.Error("a group never applied is rescaled")
	}
	want.Replicas = 3
	if !applied.Due(want, time.Minute) {
		t.Error("another number is not due")
	}
	want.Replicas, want.Dependencies = 2, "changed"
	if !applied.Due(want, time.Minute) {
		t.Error("another token or address is not due")
	}
	want.Dependencies, want.At = "", at.Add(time.Minute)
	if !applied.Due(want, time.Minute) {
		t.Error("the recheck is not due")
	}
	// The approved number alone is applied again but is no other content.
	want.At, want.Approved = at.Add(time.Second), 3
	if !applied.Due(want, time.Minute) {
		t.Error("another approved number is not due")
	}
	if !applied.Same(want) {
		t.Error("another approved number is another content")
	}
}

func TestMissingComponents(t *testing.T) {
	url, _ := deployment.ComponentEnvironNames("main-db")
	got := deployment.MissingComponents([]string{"main-db", "cache"}, map[string]string{url: "https://db.example"})
	if len(got) != 1 || got[0] != "cache" {
		t.Errorf("missing = %v, want cache", got)
	}
}

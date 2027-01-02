package observedreplicagroupjob_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/reconcile"
	observedreplicagroupjob "github.com/lablup/backend.ai/internal/worker/periodic/observedreplicagroup"
)

type store struct {
	groups   []deployment.ObservedGroup
	recorded []deployment.ObservedGroup
	missing  []string
}

func (s *store) ObservableGroups(_ context.Context, after deployment.ReplicaGroupID, limit int) ([]deployment.ObservedGroup, error) {
	i := 0
	if !after.IsZero() {
		i = slices.IndexFunc(s.groups, func(g deployment.ObservedGroup) bool { return g.ID == after }) + 1
	}
	return s.groups[i:min(i+limit, len(s.groups))], nil
}

func (s *store) RecordObservation(_ context.Context, g deployment.ObservedGroup, _ replicagroup.ReplicaGroupReport) (deployment.ObservationResult, error) {
	s.recorded = append(s.recorded, g)
	return deployment.ObservationResult{Missing: s.missing}, nil
}

// groups answers for every environment except failing, which gives an error, and silent, which
// does not answer.
type groups struct {
	failing, silent entity.ExecutionEnvironmentID
	asked           *[]entity.ExecutionEnvironmentID
}

func (g groups) Observe(ctx context.Context, env entity.ExecutionEnvironmentID, ids []replicagroup.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error) {
	*g.asked = append(*g.asked, env)
	switch env {
	case g.failing:
		return nil, errors.New("refused")
	case g.silent:
		<-ctx.Done()
		return nil, ctx.Err()
	}
	out := make([]replicagroup.ReplicaGroupReport, 0, len(ids))
	for _, id := range ids {
		out = append(out, replicagroup.ReplicaGroupReport{Group: id})
	}
	return out, nil
}

type loaded bool

func (l loaded) Loaded() bool { return bool(l) }

func environmentOf(n byte) entity.ExecutionEnvironmentID {
	return entity.NewID[entity.ExecutionEnvironmentKind](uuid.UUID{n})
}

func groupOn(n byte, env entity.ExecutionEnvironmentID) deployment.ObservedGroup {
	return deployment.ObservedGroup{ID: entity.NewID[replicagroup.ReplicaGroupKind](uuid.UUID{n}), EnvironmentID: env}
}

// The call timeout is over as soon as a call starts, so the test waits for no real time.
func TestAnEnvironmentThatFailsOrDoesNotAnswerHoldsNoOtherBack(t *testing.T) {
	t.Parallel()
	failing, silent, healthy := environmentOf(1), environmentOf(2), environmentOf(3)
	s := &store{groups: []deployment.ObservedGroup{
		groupOn(1, failing), groupOn(2, silent), groupOn(3, healthy), groupOn(4, silent), groupOn(5, healthy)}}
	var asked []entity.ExecutionEnvironmentID
	job, err := observedreplicagroupjob.New(observedreplicagroupjob.Deps{
		Store: s, Groups: groups{failing: failing, silent: silent, asked: &asked}, Runtimes: loaded(true), Clock: reconcile.SystemClock{},
	}, observedreplicagroupjob.Options{CallTimeout: time.Nanosecond, Batch: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	var recorded []deployment.ReplicaGroupID
	for _, g := range s.recorded {
		recorded = append(recorded, g.ID)
		if g.AbsentWait != 2*time.Nanosecond {
			t.Errorf("absent wait = %s, want twice the call timeout", g.AbsentWait)
		}
	}
	want := []deployment.ReplicaGroupID{s.groups[2].ID, s.groups[4].ID}
	if !slices.Equal(recorded, want) {
		t.Errorf("recorded %v, want %v", recorded, want)
	}
	n := 0
	for _, env := range asked {
		if env == silent {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the silent environment was asked %d times in a pass, want once", n)
	}
}

func TestNothingIsAskedBeforeTheEnvironmentsAreRead(t *testing.T) {
	t.Parallel()
	var asked []entity.ExecutionEnvironmentID
	job, err := observedreplicagroupjob.New(observedreplicagroupjob.Deps{
		Store: &store{groups: []deployment.ObservedGroup{groupOn(1, environmentOf(1))}}, Groups: groups{asked: &asked},
		Runtimes: loaded(false), Clock: reconcile.SystemClock{},
	}, observedreplicagroupjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 0 {
		t.Errorf("asked %v, want none", asked)
	}
}

func TestAReplicaEndsOnceItIsMissingForTheWholeWait(t *testing.T) {
	t.Parallel()
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &store{groups: []deployment.ObservedGroup{groupOn(1, environmentOf(1))}}
	var asked []entity.ExecutionEnvironmentID
	job, err := observedreplicagroupjob.New(observedreplicagroupjob.Deps{
		Store: s, Groups: groups{asked: &asked}, Runtimes: loaded(true), Clock: reconcile.SystemClock{},
	}, observedreplicagroupjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		after   time.Duration
		missing []string
		gone    bool
	}{
		{after: 0, missing: []string{"a"}},
		{after: 29 * time.Second, missing: []string{"a"}},
		{after: 30 * time.Second, missing: []string{"a"}, gone: true},
		// Seen again, it is counted from the start after this pass; the store ends only the
		// ones the report of the pass does not have either.
		{after: 31 * time.Second, gone: true},
		{after: 32 * time.Second, missing: []string{"a"}},
		{after: 61 * time.Second, missing: []string{"a"}},
		{after: 62 * time.Second, missing: []string{"a"}, gone: true},
	} {
		s.groups[0].At, s.missing = start.Add(step.after), step.missing
		if err := job.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, gone := s.recorded[len(s.recorded)-1].Gone["a"]; gone != step.gone {
			t.Fatalf("after %s: gone = %v, want %v", step.after, gone, step.gone)
		}
	}
}

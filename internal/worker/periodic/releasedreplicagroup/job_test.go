package releasedreplicagroupjob_test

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
	releasedreplicagroupjob "github.com/lablup/backend.ai/internal/worker/periodic/releasedreplicagroup"
)

type store struct {
	due     []deployment.DueGroupDeletion
	results []deployment.GroupDeletionResult
	// used is set for a group that is in use again since it was listed.
	used bool
}

func (s *store) GroupDeletionDue(context.Context, deployment.DueGroupDeletion) (bool, error) {
	return !s.used, nil
}

func (s *store) DueGroupDeletions(context.Context, time.Duration, int) ([]deployment.DueGroupDeletion, error) {
	return s.due, nil
}

func (s *store) RecordGroupDeletion(_ context.Context, _ deployment.DueGroupDeletion, result deployment.GroupDeletionResult) error {
	s.results = append(s.results, result)
	return nil
}

type groups struct {
	err    error
	absent bool
	// left is a group the cluster still has; unread fails the read of the cluster.
	left, unread bool
}

func (g groups) Delete(context.Context, entity.ExecutionEnvironmentID, replicagroup.ReplicaGroupID) error {
	return g.err
}

func (g groups) Observe(_ context.Context, _ entity.ExecutionEnvironmentID, ids []replicagroup.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error) {
	return []replicagroup.ReplicaGroupReport{{Group: ids[0], Absent: g.absent}}, nil
}

func (g groups) ConfirmAbsentGroup(context.Context, entity.ExecutionEnvironmentID, replicagroup.ReplicaGroupID) (bool, error) {
	if g.unread {
		return false, errors.New("the cluster does not answer")
	}
	return !g.left, nil
}

type loaded bool

func (l loaded) Loaded() bool { return bool(l) }

func TestResultsOfADeletion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		confirm bool
		groups  groups
		want    deployment.GroupDeletionResult
	}{
		{name: "first deletion, absent at once", groups: groups{absent: true}, want: deployment.GroupDeletionAsked},
		{name: "confirmed absent", confirm: true, groups: groups{absent: true}, want: deployment.GroupDeletionGone},
		{name: "absent from the cache alone", confirm: true, groups: groups{absent: true, left: true}, want: deployment.GroupDeletionAsked},
		{name: "the cluster is not read", confirm: true, groups: groups{absent: true, unread: true}, want: deployment.GroupDeletionFailed},
		{name: "still there", confirm: true, want: deployment.GroupDeletionAsked},
		{name: "error", confirm: true, groups: groups{err: errors.New("unreachable")}, want: deployment.GroupDeletionFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := &store{due: []deployment.DueGroupDeletion{{ID: entity.NewID[replicagroup.ReplicaGroupKind](uuid.UUID{1}), Confirm: tc.confirm}}}
			job, err := releasedreplicagroupjob.New(releasedreplicagroupjob.Deps{
				Store: s, Groups: tc.groups, Runtimes: loaded(true), Clock: reconcile.SystemClock{},
			}, releasedreplicagroupjob.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if err := job.Once(t.Context()); err != nil {
				t.Fatal(err)
			}
			if len(s.results) != 1 || s.results[0] != tc.want {
				t.Errorf("results = %v, want %v", s.results, tc.want)
			}
		})
	}
}

type deletions struct {
	groups
	asked *int
}

func (d deletions) Delete(context.Context, entity.ExecutionEnvironmentID, replicagroup.ReplicaGroupID) error {
	*d.asked++
	return nil
}

func TestAGroupInUseAgainIsNotDeleted(t *testing.T) {
	t.Parallel()
	s := &store{used: true, due: []deployment.DueGroupDeletion{{ID: entity.NewID[replicagroup.ReplicaGroupKind](uuid.UUID{1})}}}
	asked := 0
	job, err := releasedreplicagroupjob.New(releasedreplicagroupjob.Deps{
		Store: s, Groups: deletions{asked: &asked}, Runtimes: loaded(true), Clock: reconcile.SystemClock{},
	}, releasedreplicagroupjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if asked != 0 || len(s.results) != 0 {
		t.Errorf("deletions = %d, results = %v, want none", asked, s.results)
	}
}

type silent struct{ groups }

func (silent) Delete(ctx context.Context, _ entity.ExecutionEnvironmentID, _ replicagroup.ReplicaGroupID) error {
	<-ctx.Done()
	return ctx.Err()
}

// The deletions after one that got no answer in time are not asked and are told apart.
func TestADeletionNotAskedIsSkipped(t *testing.T) {
	t.Parallel()
	due := []deployment.DueGroupDeletion{
		{ID: entity.NewID[replicagroup.ReplicaGroupKind](uuid.UUID{1})},
		{ID: entity.NewID[replicagroup.ReplicaGroupKind](uuid.UUID{2})},
	}
	s := &store{due: due}
	job, err := releasedreplicagroupjob.New(releasedreplicagroupjob.Deps{
		Store: s, Groups: silent{}, Runtimes: loaded(true), Clock: reconcile.SystemClock{},
	}, releasedreplicagroupjob.Options{CallTimeout: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := []deployment.GroupDeletionResult{deployment.GroupDeletionFailed, deployment.GroupDeletionSkipped}
	if !slices.Equal(s.results, want) {
		t.Errorf("results = %v, want %v", s.results, want)
	}
}

// unreadable is an environment of which the read that confirms an absence fails.
type unreadable struct {
	groups
	deleted *[]replicagroup.ReplicaGroupID
}

func (u unreadable) Delete(_ context.Context, _ entity.ExecutionEnvironmentID, id replicagroup.ReplicaGroupID) error {
	*u.deleted = append(*u.deleted, id)
	return nil
}

func TestAnEnvironmentThatIsNotReadIsNotCalledAgainInThePass(t *testing.T) {
	t.Parallel()
	group := func(id byte) deployment.DueGroupDeletion {
		return deployment.DueGroupDeletion{ID: entity.NewID[replicagroup.ReplicaGroupKind](uuid.UUID{id}), Confirm: true}
	}
	s := &store{due: []deployment.DueGroupDeletion{group(1), group(2)}}
	var deleted []replicagroup.ReplicaGroupID
	job, err := releasedreplicagroupjob.New(releasedreplicagroupjob.Deps{
		Store: s, Groups: unreadable{groups: groups{absent: true, unread: true}, deleted: &deleted},
		Runtimes: loaded(true), Clock: reconcile.SystemClock{},
	}, releasedreplicagroupjob.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []deployment.GroupDeletionResult{deployment.GroupDeletionFailed, deployment.GroupDeletionSkipped}; !slices.Equal(s.results, want) {
		t.Errorf("results = %v, want %v", s.results, want)
	}
	if len(deleted) != 1 || deleted[0] != s.due[0].ID {
		t.Errorf("deleted = %v, want the first group alone", deleted)
	}
}

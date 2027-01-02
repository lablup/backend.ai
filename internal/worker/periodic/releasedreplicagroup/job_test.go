package releasedreplicagroupjob_test

import (
	"context"
	"errors"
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
}

func (g groups) Delete(context.Context, entity.ExecutionEnvironmentID, replicagroup.ReplicaGroupID) error {
	return g.err
}

func (g groups) Observe(_ context.Context, _ entity.ExecutionEnvironmentID, ids []replicagroup.ReplicaGroupID) ([]replicagroup.ReplicaGroupReport, error) {
	return []replicagroup.ReplicaGroupReport{{Group: ids[0], Absent: g.absent}}, nil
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

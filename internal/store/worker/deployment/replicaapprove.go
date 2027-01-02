package workerdeployment

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// approve judges the number of the group against the usage limits and stores it. A refusal keeps
// the stored number.
func (s *Store) approve(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, want deployment.AppliedGroup) (*rejection, error) {
	id := groupIDs([]uuid.UUID{r.ID})[0]
	message, err := s.collab.Contents.CheckReplicas(ctx, tx, deployment.ReplicaCheck{
		Group: id, Owner: r.OwnerID, Project: r.ProjectID, Domain: r.DomainID, ResourceGroup: r.ResourceGroupID,
		Target: want.Target, Approved: want.Approved, Stored: r.ApprovedReplicaCount,
	})
	if err != nil {
		return nil, fmt.Errorf("check the usage limits of the replica group %s: %w", id, err)
	}
	if message != "" {
		return &rejection{code: deployment.CodeGroupLimit, message: message}, nil
	}
	if err := s.q.SetApprovedReplicas(ctx, tx, sqlgen.SetApprovedReplicasParams{Approved: want.Approved, ID: r.ID}); err != nil {
		return nil, fmt.Errorf("store the approved number of the replica group %s: %w", id, err)
	}
	return nil, nil
}

// effective is what a group is to be applied with while the usage limits decide the number.
type effective struct {
	apply deployment.AppliedGroup
	// held is set when the group keeps its approved number instead of the one it asks for.
	held bool
}

// limited returns the apply of a group whose increase was refused, false for a group that is
// not applied: only a revision applied already runs on with the approved number.
func limited(r sqlgen.EnvironmentGroupsRow, w wantedGroup) (effective, bool, error) {
	applied := w.record.Applied
	stored := r.ApprovedReplicaCount
	if applied == nil || applied.Target != w.apply.Target || stored < 1 {
		return effective{}, false, nil
	}
	want := w.apply
	replacing := r.TargetRevisionID.Valid && r.CurrentRevisionID.Valid && r.TargetRevisionID.UUID != r.CurrentRevisionID.UUID
	surge := int32(0)
	if replacing {
		surge = want.MaxSurge
	}
	number := min(want.Replicas, max(stored-surge, 1))
	steps, err := deployment.StepsOf(r.Strategy, r.StrategySettings, number)
	if err != nil {
		return effective{}, false, fmt.Errorf("read the rolling settings of the replica group %s: %w", r.ID, err)
	}
	// The surge stays within the approved number.
	if replacing && steps.MaxSurge > stored-number {
		steps.MaxSurge = stored - number
		if steps.MaxSurge == 0 && steps.MaxUnavailable == 0 {
			steps.MaxUnavailable = 1
		}
	}
	want.Replicas, want.Approved = number, stored
	want.MaxSurge, want.MaxUnavailable = steps.MaxSurge, steps.MaxUnavailable
	return effective{apply: want, held: true}, true, nil
}

// asked returns what the next apply of a group uses before the usage limits are judged, false
// when there is nothing to apply. While a refusal backs off an increase is not judged again.
func (s *Store) asked(r sqlgen.EnvironmentGroupsRow, w wantedGroup) (effective, bool, error) {
	out := effective{apply: w.apply}
	sameRevision := w.record.Applied != nil && w.record.Applied.Target == w.apply.Target
	grows := w.apply.Approved > r.ApprovedReplicaCount || (!sameRevision && w.apply.Approved == r.ApprovedReplicaCount)
	if r.LimitDeferred && grows {
		held, ok, err := limited(r, w)
		if err != nil || !ok {
			return effective{}, false, err
		}
		out = held
	}
	return out, w.record.Applied.Due(out.apply, s.applyRecheck), nil
}

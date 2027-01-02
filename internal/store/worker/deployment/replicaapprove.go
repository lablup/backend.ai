package workerdeployment

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/deployment/internal/sqlgen"
)

// approval is a number to approve.
type approval struct {
	apply deployment.AppliedGroup
	// memory is the memory of one whole device of the revision.
	memory int64
}

// approve judges the number of the group against the usage limits and stores it. A refusal keeps
// the stored number.
func (s *Store) approve(ctx context.Context, tx pgx.Tx, r sqlgen.EnvironmentGroupsRow, a approval) (*rejection, error) {
	id := groupIDs([]uuid.UUID{r.ID})[0]
	message, err := s.collab.Contents.CheckReplicas(ctx, tx, deployment.ReplicaCheck{
		Group: id, Owner: r.OwnerID, Project: r.ProjectID, Domain: r.DomainID, ResourceGroup: r.ResourceGroupID,
		Target: a.apply.Target, Approved: a.apply.Approved, DeviceMemory: a.memory,
	})
	if err != nil {
		return nil, fmt.Errorf("check the usage limits of the replica group %s: %w", id, err)
	}
	if message != "" {
		return &rejection{code: deployment.CodeGroupLimit, message: message}, nil
	}
	if err := s.q.SetApprovedReplicas(ctx, tx, sqlgen.SetApprovedReplicasParams{Approved: a.apply.Approved, ID: r.ID}); err != nil {
		return nil, fmt.Errorf("store the approved number of the replica group %s: %w", id, err)
	}
	return nil, nil
}

// approvalOf is the approval of apply with the content spec. The same revision without a bigger
// number keeps the device memory it was approved with, whatever the devices are now.
func approvalOf(r sqlgen.EnvironmentGroupsRow, record deployment.EnvironmentGroupRecord, apply deployment.AppliedGroup, spec replicagroup.ReplicaGroupSpec) approval {
	out := approval{apply: apply}
	// The first revision of a spec is the target.
	if len(spec.Revisions) > 0 && spec.Revisions[0].Container.Devices != nil {
		out.memory = spec.Revisions[0].Container.Devices.MemoryBytes
	}
	same := record.ApprovedRevision != nil && *record.ApprovedRevision == apply.Target
	if same && record.ApprovedDeviceMemory > 0 && apply.Approved <= r.ApprovedReplicaCount {
		out.memory = record.ApprovedDeviceMemory
	}
	return out
}

// effective is what a group is to be applied with while the usage limits decide the number.
type effective struct {
	apply deployment.AppliedGroup
	// held is set when the group keeps the applied revision and an approved number instead of
	// what it asks for.
	held bool
	// rejudge is set when the approved number is of another revision than the applied one, so
	// that the applied one has to be judged before it is applied.
	rejudge bool
}

// limited returns the apply of a group whose increase was refused, false for a group that is
// not applied: only a revision applied already runs on, with its approved number.
func limited(r sqlgen.EnvironmentGroupsRow, w wantedGroup) (effective, bool, error) {
	applied := w.record.Applied
	if applied == nil || r.ApprovedReplicaCount < 1 {
		return effective{}, false, nil
	}
	out := effective{held: true}
	stored := r.ApprovedReplicaCount
	if w.record.ApprovedRevision == nil || *w.record.ApprovedRevision != applied.Target {
		out.rejudge, stored = true, applied.Approved
	}
	if stored < 1 {
		return effective{}, false, nil
	}
	want := w.apply
	want.Target = applied.Target
	replacing := r.CurrentRevisionID.Valid && r.CurrentRevisionID.UUID != applied.Target.UUID()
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
	out.apply = want
	return out, true, nil
}

// asked returns what the next apply of a group uses before the usage limits are judged, false
// when there is nothing to apply. While a refusal backs off an increase is not judged again; a
// revision other than the approved one counts as an increase whatever its number.
func (s *Store) asked(r sqlgen.EnvironmentGroupsRow, w wantedGroup) (effective, bool, error) {
	out := effective{apply: w.apply}
	same := w.record.ApprovedRevision != nil && *w.record.ApprovedRevision == w.apply.Target
	if r.LimitDeferred && (!same || w.apply.Approved > r.ApprovedReplicaCount) {
		held, ok, err := limited(r, w)
		if err != nil || !ok {
			return effective{}, false, err
		}
		out = held
	}
	return out, w.record.Applied.Due(out.apply, s.applyRecheck), nil
}

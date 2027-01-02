package workersession

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/replicausage"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// heldReplicas is one row for each replica without a session that counts against the concurrent
// sessions, as the arrays of the queries that count them.
type heldReplicas struct {
	users, projects, groups, domains []uuid.UUID
}

func readHeldReplicas(ctx context.Context, usage *replicausage.Reader, db sqlgen.DBTX) (heldReplicas, error) {
	var out heldReplicas
	groups, err := usage.Groups(ctx, db, replicausage.Filter{})
	if err != nil {
		return out, err
	}
	for _, g := range groups {
		for range g.Replicas {
			out.users = append(out.users, g.Owner.UUID())
			out.projects = append(out.projects, g.Project.UUID())
			out.groups = append(out.groups, g.ResourceGroup.UUID())
			out.domains = append(out.domains, g.Domain.UUID())
		}
	}
	return out, nil
}

// scopeFilter selects the replica groups a policy counts.
func scopeFilter(scope string, id uuid.UUID, group *entity.ResourceGroupID) (replicausage.Filter, error) {
	out := replicausage.Filter{ResourceGroup: group}
	switch scope {
	case scopeUser:
		owner := entity.NewID[entity.UserKind](id)
		out.Owner = &owner
	case scopeProject:
		project := entity.NewID[entity.ProjectKind](id)
		out.Project = &project
	case scopeDomain:
		domain := entity.NewID[entity.DomainKind](id)
		out.Domain = &domain
	default:
		return out, fmt.Errorf("unknown scope %q of a resource policy", scope)
	}
	return out, nil
}

// quantityArrays are the slots of the queries that take what the replicas hold.
func quantityArrays(slots []replicausage.Slot) (ids []uuid.UUID, quantities []string) {
	for _, s := range slots {
		ids = append(ids, s.ID)
		quantities = append(quantities, replicausage.Text(s.Quantity))
	}
	return ids, quantities
}

// CheckReplicas says why a replica group may not hold in.Approved replicas, empty when it may. A
// number and revision that raise nothing the group holds are not judged. The rules are those of the placement of a session: the policies of the owner, the
// project and the domain with the concurrent sessions and the total slots, each replica counting
// as a session. It takes the locks of the session creations of the owners and then the lock of
// the placements, which last until the transaction ends.
func (r *ReplicaSessions) CheckReplicas(ctx context.Context, tx pgx.Tx, in deployment.ReplicaCheck) (string, error) {
	only := replicausage.Filter{Only: uuid.NullUUID{UUID: in.Group.UUID(), Valid: true}}
	before, err := r.usage.Total(ctx, tx, only)
	if err != nil {
		return "", err
	}
	only.Approved = pgtype.Int4{Int32: in.Approved, Valid: true}
	only.Revision = uuid.NullUUID{UUID: in.Target.UUID(), Valid: true}
	only.DeviceMemory = pgtype.Int8{Int64: in.DeviceMemory, Valid: true}
	only.Surge = pgtype.Int4{Int32: in.Surge, Valid: true}
	// No previous one replaces the stored one with the nil id, which is no revision.
	only.PreviousRevision = uuid.NullUUID{Valid: true}
	if p := in.Previous; p != nil {
		only.PreviousRevision.UUID = p.Revision.UUID()
		only.PreviousReplicas = pgtype.Int4{Int32: p.Replicas, Valid: true}
		only.PreviousMemory = pgtype.Int8{Int64: p.DeviceMemory, Valid: true}
	}
	after, err := r.usage.Total(ctx, tx, only)
	if err != nil {
		return "", err
	}
	more, demand := growth(before, after)
	if !more && len(demand) == 0 {
		return "", nil
	}
	owners := []uuid.UUID{in.Owner.UUID(), in.Project.UUID(), in.Domain.UUID()}
	if err := r.q.LockReplicaOwners(ctx, tx, owners); err != nil {
		return "", fmt.Errorf("lock the owners: %w", err)
	}
	if err := r.q.LockScheduler(ctx, tx, scheduleLockName); err != nil {
		return "", fmt.Errorf("lock the scheduler: %w", err)
	}
	policies, err := r.q.ApplicablePolicies(ctx, tx, sqlgen.ApplicablePoliciesParams{
		UserID: nullUUID(&in.Owner), ResourceGroupID: in.ResourceGroup, ProjectID: in.Project,
	})
	if err != nil {
		return "", fmt.Errorf("read the resource policies: %w", err)
	}
	for _, pol := range policies {
		rg := uuid.NullUUID{}
		if pol.PerGroup {
			rg = uuid.NullUUID{UUID: in.ResourceGroup.UUID(), Valid: true}
		}
		var ofGroup *entity.ResourceGroupID
		if pol.PerGroup {
			ofGroup = &in.ResourceGroup
		}
		filter, err := scopeFilter(pol.Scope, pol.ScopeID.UUID(), ofGroup)
		if err != nil {
			return "", err
		}
		filter.Except = only.Only
		others, err := r.usage.Total(ctx, tx, filter)
		if err != nil {
			return "", err
		}
		got, err := exceeds(ctx, r.q, tx, limitCheck{
			policy: pol, group: rg, demand: demand, replicaSlots: others.Slots,
			// The queries add one session of their own.
			replicas: max(others.Replicas+after.Replicas-1, 0),
		})
		if err != nil {
			return "", err
		}
		if more && got.SessionsExceeded {
			return fmt.Sprintf("the %s resource policy limits the concurrent sessions, replicas included", pol.Scope), nil
		}
		if got.SlotName != "" {
			return session.ResourceLimit{Scope: pol.Scope, PerGroup: pol.PerGroup, Slot: got.SlotName, Quantity: got.Quantity}.Message(), nil
		}
	}
	return "", nil
}

// growth is what after holds past before: whether it has more replicas, and the slots that hold
// more, each with its whole quantity after.
func growth(before, after replicausage.Total) (more bool, demand []replicausage.Slot) {
	for _, s := range after.Slots {
		i := slices.IndexFunc(before.Slots, func(b replicausage.Slot) bool { return b.ID == s.ID })
		if i < 0 && s.Quantity.Sign() > 0 || i >= 0 && s.Quantity.Cmp(before.Slots[i].Quantity) > 0 {
			demand = append(demand, s)
		}
	}
	return after.Replicas > before.Replicas, demand
}

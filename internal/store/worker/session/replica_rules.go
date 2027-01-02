package workersession

import (
	"context"
	"fmt"
	"math/big"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/sessionprofile"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// owners are the rows the session of a replica belongs to: the policy of the domain and the rows of
// the project and the owner.
type owners struct {
	project sqlgen.GetReplicaProjectRow
	user    sqlgen.GetReplicaOwnerRow
	domain  *entity.ResourcePolicyID
}

// deploymentIDs are the ids of the owners and the resource group of a replica.
type deploymentIDs struct {
	project entity.ProjectID
	user    entity.UserID
	domain  entity.DomainID
	group   entity.ResourceGroupID
}

// policyRef is a place a resource policy is read from: the policy of an owner counts the pending
// sessions of the owner in every resource group, and the policy of the assignment of the resource
// group only those in that group.
type policyRef struct {
	id    entity.ResourcePolicyID
	user  *entity.UserID
	proj  *entity.ProjectID
	dom   *entity.DomainID
	group *entity.ResourceGroupID
}

// policyRefs lists the places of the policies of the three owners.
func policyRefs(ids deploymentIDs, o owners, assigned sessionprofile.Policies) []policyRef {
	var out []policyRef
	g := ids.group
	add := func(id *entity.ResourcePolicyID, ref policyRef) {
		if id != nil {
			ref.id = *id
			out = append(out, ref)
		}
	}
	add(o.project.ResourcePolicyID, policyRef{proj: &ids.project})
	add(assigned.Project, policyRef{proj: &ids.project, group: &g})
	add(&o.user.ResourcePolicyID, policyRef{user: &ids.user})
	add(assigned.User, policyRef{user: &ids.user, group: &g})
	add(o.domain, policyRef{dom: &ids.domain})
	add(assigned.Domain, policyRef{dom: &ids.domain, group: &g})
	return out
}

// policyScope is what the policies of a replica session are read for.
type policyScope struct {
	ids    deploymentIDs
	owners owners
	// assigned are the policies of the resource group assignments of the owners.
	assigned sessionprofile.Policies
	admit    admission
}

// checkPolicies reads the resource policies that apply and the pending sessions of the owners and
// calls the rule of the domain. The second result is the reason the rule refused the plan. The
// limits of the running sessions are checked when the session is placed.
func (r *ReplicaSessions) checkPolicies(ctx context.Context, tx pgx.Tx, sc policyScope, plan session.Plan) (string, error) {
	ids := sc.ids
	// The lock of a creation by a scale is held already; an advisory lock stays until the
	// transaction ends, also when the savepoint of the creation is rolled back.
	if sc.admit == admitSession {
		lock := []uuid.UUID{ids.user.UUID(), ids.project.UUID(), ids.domain.UUID()}
		if err := r.q.LockReplicaOwners(ctx, tx, lock); err != nil {
			return "", fmt.Errorf("lock the owners: %w", err)
		}
	}
	refs := policyRefs(ids, sc.owners, sc.assigned)
	policies := make([]session.Policy, 0, len(refs))
	for _, ref := range refs {
		p, err := r.policy(ctx, tx, ref)
		if err != nil {
			return "", err
		}
		if sc.admit == admitContent {
			p.MaxPendingSessionCount, p.PendingLimits = nil, nil
		}
		policies = append(policies, p)
	}
	if err := session.CheckPolicies(plan, policies); err != nil {
		return err.Error(), nil
	}
	return "", nil
}

func (r *ReplicaSessions) policy(ctx context.Context, tx pgx.Tx, ref policyRef) (session.Policy, error) {
	row, err := r.q.GetReplicaPolicy(ctx, tx, ref.id)
	if err != nil {
		return session.Policy{}, fmt.Errorf("read the resource policy: %w", err)
	}
	p := session.Policy{
		MaxContainersPerSession: int4(row.MaxContainersPerSession), MaxPendingSessionCount: int4(row.MaxPendingSessionCount),
		MaxTier: int4(row.MaxTier), UIDMin: int4(row.ContainerUidMin), UIDMax: int4(row.ContainerUidMax),
	}
	if row.AllowSudo.Valid {
		p.AllowSudo = &row.AllowSudo.Bool
	}
	if row.HasPendingResourceLimit {
		limits, err := r.q.ListReplicaPendingLimits(ctx, tx, ref.id)
		if err != nil {
			return p, fmt.Errorf("read the pending limits: %w", err)
		}
		p.PendingLimits = make(map[string]*big.Rat, len(limits))
		for _, l := range limits {
			q, ok := new(big.Rat).SetString(l.Quantity)
			if !ok {
				return p, fmt.Errorf("pending limit of %s: %q is not a number", l.SlotName, l.Quantity)
			}
			p.PendingLimits[l.SlotName] = q
		}
	}
	p.Pending, err = r.pendingOf(ctx, tx, ref)
	return p, err
}

// pendingOf counts the pending sessions of the owner of a policy place, in the resource group of
// the place or in every one.
func (r *ReplicaSessions) pendingOf(ctx context.Context, tx pgx.Tx, ref policyRef) (session.PendingUsage, error) {
	user, proj, dom, group := nullID(ref.user), nullID(ref.proj), nullID(ref.dom), nullID(ref.group)
	count, err := r.q.CountReplicaPending(ctx, tx, sqlgen.CountReplicaPendingParams{UserID: user, ProjectID: proj, DomainID: dom, ResourceGroupID: group})
	if err != nil {
		return session.PendingUsage{}, fmt.Errorf("count the pending sessions: %w", err)
	}
	held, err := r.q.ListReplicaPendingSlots(ctx, tx, sqlgen.ListReplicaPendingSlotsParams{UserID: user, ProjectID: proj, DomainID: dom, ResourceGroupID: group})
	if err != nil {
		return session.PendingUsage{}, fmt.Errorf("read the pending slots: %w", err)
	}
	usage := session.PendingUsage{Count: count, Slots: make(map[string]*big.Rat, len(held))}
	for _, h := range held {
		q, ok := new(big.Rat).SetString(h.Requested)
		if !ok {
			return session.PendingUsage{}, fmt.Errorf("pending slots of %s: %q is not a number", h.SlotName, h.Requested)
		}
		usage.Slots[h.SlotName] = q
	}
	return usage, nil
}

// int4 is the value of a nullable column, or nil.
func int4(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

// nullID is the id of an optional owner, or a null id.
func nullID[T interface{ UUID() uuid.UUID }](id *T) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: (*id).UUID(), Valid: true}
}

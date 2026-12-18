package workersession

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/worker/session/internal/sqlgen"
)

// owners are the rows the session of a replica belongs to: the project, the owner and the domain
// with the policy and the profile each holds.
type owners struct {
	project sqlgen.GetReplicaProjectRow
	user    sqlgen.GetReplicaOwnerRow
	domain  sqlgen.GetReplicaDomainRow
}

// assigned are the profile (or policy) of the resource group assignment of each owner.
type assigned[T any] struct{ project, user, domain *T }

// groupAssignments are the profiles and policies the resource group assigns to the project, the
// user and the domain.
type groupAssignments struct {
	profiles assigned[entity.SessionProfileID]
	policies assigned[entity.ResourcePolicyID]
}

func (r *ReplicaSessions) assignments(ctx context.Context, tx pgx.Tx, in deploymentIDs) (groupAssignments, error) {
	var out groupAssignments
	p, found, err := db.Optional(r.q.GetReplicaProjectAssignment(ctx, tx, sqlgen.GetReplicaProjectAssignmentParams{ProjectID: in.project, ResourceGroupID: in.group}))
	if err != nil {
		return out, fmt.Errorf("read the project assignment: %w", err)
	}
	if found {
		out.profiles.project, out.policies.project = p.SessionProfileID, p.ResourcePolicyID
	}
	u, found, err := db.Optional(r.q.GetReplicaUserAssignment(ctx, tx, sqlgen.GetReplicaUserAssignmentParams{UserID: in.user, ResourceGroupID: in.group}))
	if err != nil {
		return out, fmt.Errorf("read the user assignment: %w", err)
	}
	if found {
		out.profiles.user, out.policies.user = u.SessionProfileID, u.ResourcePolicyID
	}
	d, found, err := db.Optional(r.q.GetReplicaDomainAssignment(ctx, tx, sqlgen.GetReplicaDomainAssignmentParams{DomainID: in.domain, ResourceGroupID: in.group}))
	if err != nil {
		return out, fmt.Errorf("read the domain assignment: %w", err)
	}
	if found {
		out.profiles.domain, out.policies.domain = d.SessionProfileID, d.ResourcePolicyID
	}
	return out, nil
}

// deploymentIDs are the ids of the owners and the resource group of a replica.
type deploymentIDs struct {
	project entity.ProjectID
	user    entity.UserID
	domain  entity.DomainID
	group   entity.ResourceGroupID
}

// targetProfile is the profile of a target: the one linked to the resource group when there is
// one, else the profile of the target itself.
func targetProfile(assigned, own *entity.SessionProfileID) *entity.SessionProfileID {
	if assigned != nil {
		return assigned
	}
	return own
}

// profiles lists the profiles in the order the values are taken, as the session create does: the
// project, the personal values of the user, the user, the domain, then the resource group.
func (r *ReplicaSessions) profiles(ctx context.Context, tx pgx.Tx, ids []*entity.SessionProfileID, personal session.Profile) ([]session.Profile, error) {
	var out []session.Profile
	for i, id := range ids {
		if i == 1 {
			out = append(out, personal)
		}
		if id == nil {
			continue
		}
		p, err := r.profile(ctx, tx, *id)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// profile reads one session profile with its slots and mounts.
func (r *ReplicaSessions) profile(ctx context.Context, tx pgx.Tx, id entity.SessionProfileID) (session.Profile, error) {
	row, err := r.q.GetReplicaProfile(ctx, tx, id)
	if err != nil {
		return session.Profile{}, fmt.Errorf("read the session profile: %w", err)
	}
	p := session.Profile{ImageID: row.KernelImageID, SupplementaryGIDs: row.SupplementaryGids}
	if row.ContainerUid.Valid {
		p.UID = &row.ContainerUid.Int32
	}
	if row.ContainerMainGid.Valid {
		p.MainGID = &row.ContainerMainGid.Int32
	}
	if row.UseSudo.Valid {
		p.UseSudo = &row.UseSudo.Bool
	}
	if row.ClusterMode.Valid {
		m := session.ClusterMode(row.ClusterMode.String)
		p.ClusterMode = &m
	}
	if row.InterpolationDelimiters != nil {
		var delims []session.Delimiter
		if err := json.Unmarshal(row.InterpolationDelimiters, &delims); err != nil {
			return p, fmt.Errorf("read the delimiters of the session profile: %w", err)
		}
		p.Interpolation = &session.Interpolation{Delimiters: delims}
	}
	if row.KernelSharedMemory.Valid {
		p.Shmem = &row.KernelSharedMemory.Int64
	}
	if row.KernelStartupCommand.Valid {
		p.StartupCommand = &row.KernelStartupCommand.String
	}
	if row.KernelBootstrapScript.Valid {
		p.BootstrapScript = &row.KernelBootstrapScript.String
	}
	if row.KernelBatchTimeoutSeconds.Valid {
		p.BatchTimeoutSec = &row.KernelBatchTimeoutSeconds.Int32
	}
	var environ map[string]string
	if len(row.KernelEnviron) > 0 {
		if err := json.Unmarshal(row.KernelEnviron, &environ); err != nil {
			return p, fmt.Errorf("read the environment of the session profile: %w", err)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(environ)) {
		p.Environ = append(p.Environ, session.EnvironInput{Key: k, Value: environ[k]})
	}
	slots, err := r.q.ListReplicaProfileSlots(ctx, tx, id)
	if err != nil {
		return p, fmt.Errorf("read the slots of the session profile: %w", err)
	}
	for _, sl := range slots {
		p.Slots = append(p.Slots, session.SlotInput{SlotName: sl.SlotName, Quantity: sl.Quantity})
	}
	mounts, err := r.q.ListReplicaProfileMounts(ctx, tx, id)
	if err != nil {
		return p, fmt.Errorf("read the mounts of the session profile: %w", err)
	}
	for _, m := range mounts {
		mi := session.MountInput{VFolderID: m.VfolderID}
		if m.Subpath.Valid {
			mi.Subpath = &m.Subpath.String
		}
		if m.MountDestination.Valid {
			mi.MountDestination = &m.MountDestination.String
		}
		if m.MountPermission.Valid {
			mi.Permission = &m.MountPermission.String
		}
		p.Mounts = append(p.Mounts, mi)
	}
	return p, nil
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
func policyRefs(ids deploymentIDs, o owners, as groupAssignments) []policyRef {
	var out []policyRef
	g := ids.group
	add := func(id *entity.ResourcePolicyID, ref policyRef) {
		if id != nil {
			ref.id = *id
			out = append(out, ref)
		}
	}
	add(o.project.ResourcePolicyID, policyRef{proj: &ids.project})
	add(as.policies.project, policyRef{proj: &ids.project, group: &g})
	add(&o.user.ResourcePolicyID, policyRef{user: &ids.user})
	add(as.policies.user, policyRef{user: &ids.user, group: &g})
	add(o.domain.ResourcePolicyID, policyRef{dom: &ids.domain})
	add(as.policies.domain, policyRef{dom: &ids.domain, group: &g})
	return out
}

// policyScope is what the policies of a replica session are read for.
type policyScope struct {
	ids    deploymentIDs
	owners owners
	as     groupAssignments
}

// checkPolicies reads the resource policies that apply and the pending sessions of the owners and
// calls the rule of the domain. The second result is the reason the rule refused the plan. The
// limits of the running sessions are checked when the session is placed.
func (r *ReplicaSessions) checkPolicies(ctx context.Context, tx pgx.Tx, sc policyScope, plan session.Plan) (string, error) {
	ids := sc.ids
	// The lock of a creation by a scale is held already; an advisory lock stays until the
	// transaction ends, also when the savepoint of the creation is rolled back.
	lock := []uuid.UUID{ids.user.UUID(), ids.project.UUID(), ids.domain.UUID()}
	if err := r.q.LockReplicaOwners(ctx, tx, lock); err != nil {
		return "", fmt.Errorf("lock the owners: %w", err)
	}
	refs := policyRefs(ids, sc.owners, sc.as)
	policies := make([]session.Policy, 0, len(refs))
	for _, ref := range refs {
		p, err := r.policy(ctx, tx, ref)
		if err != nil {
			return "", err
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

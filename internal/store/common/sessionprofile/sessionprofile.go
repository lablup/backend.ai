package sessionprofile

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/sessionvalues"
	"github.com/lablup/backend.ai/internal/store/common/db"
	sqlgen "github.com/lablup/backend.ai/internal/store/common/sessionprofile/internal/sqlgen"
)

// Reader reads the session profiles.
type Reader struct{ q *sqlgen.Queries }

// New returns the reader.
func New() *Reader { return &Reader{q: sqlgen.New()} }

// Targets are the project, the user, the domain and the resource group of a session.
type Targets struct {
	Project       entity.ProjectID
	User          entity.UserID
	Domain        entity.DomainID
	ResourceGroup entity.ResourceGroupID
}

// Policies are the resource policies the resource group assigns to the targets; nil is a target
// with none.
type Policies struct{ Project, User, Domain *entity.ResourcePolicyID }

// Result is what Read returns.
type Result struct {
	// Profiles are the profiles in the order the values are taken in. The personal values of the
	// user are one of them; a target with no profile has no entry.
	Profiles []sessionvalues.Profile
	// AssignedPolicies are the resource policies of the resource group assignments.
	AssignedPolicies Policies
}

// assignment is a resource group assignment of a target; the zero value is no assignment.
type assignment struct {
	profile *entity.SessionProfileID
	policy  *entity.ResourcePolicyID
}

// AssignedPolicies returns the resource policies of the resource group assignments of the
// targets, without reading a session profile.
func (r *Reader) AssignedPolicies(ctx context.Context, tx pgx.Tx, t Targets) (Policies, error) {
	a, err := r.assignments(ctx, tx, t)
	return a.policies(), err
}

// assignments are the resource group assignments of the targets.
type assignments struct{ project, user, domain assignment }

func (a assignments) policies() Policies {
	return Policies{Project: a.project.policy, User: a.user.policy, Domain: a.domain.policy}
}

func (r *Reader) assignments(ctx context.Context, tx pgx.Tx, t Targets) (assignments, error) {
	var out assignments
	var err error
	if out.project, err = r.projectAssignment(ctx, tx, t); err != nil {
		return out, err
	}
	if out.user, err = r.userAssignment(ctx, tx, t); err != nil {
		return out, err
	}
	out.domain, err = r.domainAssignment(ctx, tx, t)
	return out, err
}

// Read returns the profiles of the targets. A target that does not exist is an error.
func (r *Reader) Read(ctx context.Context, tx pgx.Tx, t Targets) (Result, error) {
	var out Result
	a, err := r.assignments(ctx, tx, t)
	if err != nil {
		return out, err
	}
	project, user, domain := a.project, a.user, a.domain
	out.AssignedPolicies = a.policies()

	projectOwn, err := r.q.GetProjectProfile(ctx, tx, t.Project)
	if err != nil {
		return out, fmt.Errorf("read the profile of the project: %w", err)
	}
	account, err := r.q.GetUserProfile(ctx, tx, t.User)
	if err != nil {
		return out, fmt.Errorf("read the profile of the user: %w", err)
	}
	domainOwn, err := r.q.GetDomainProfile(ctx, tx, t.Domain)
	if err != nil {
		return out, fmt.Errorf("read the profile of the domain: %w", err)
	}
	group, err := r.q.GetResourceGroupProfile(ctx, tx, t.ResourceGroup)
	if err != nil {
		return out, fmt.Errorf("read the profile of the resource group: %w", err)
	}

	personal := sessionvalues.Profile{SupplementaryGIDs: account.ContainerGids}
	if account.ContainerUid.Valid {
		personal.UID = &account.ContainerUid.Int32
	}
	if account.ContainerMainGid.Valid {
		personal.MainGID = &account.ContainerMainGid.Int32
	}
	if err := r.add(ctx, tx, &out, targetProfile(project.profile, projectOwn)); err != nil {
		return out, err
	}
	out.Profiles = append(out.Profiles, personal)
	for _, id := range []*entity.SessionProfileID{
		targetProfile(user.profile, account.SessionProfileID), targetProfile(domain.profile, domainOwn), group,
	} {
		if err := r.add(ctx, tx, &out, id); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (r *Reader) projectAssignment(ctx context.Context, tx pgx.Tx, t Targets) (assignment, error) {
	row, _, err := db.Optional(r.q.GetProjectAssignment(ctx, tx, sqlgen.GetProjectAssignmentParams{ProjectID: t.Project, ResourceGroupID: t.ResourceGroup}))
	if err != nil {
		return assignment{}, fmt.Errorf("read the project assignment: %w", err)
	}
	return assignment{row.SessionProfileID, row.ResourcePolicyID}, nil
}

func (r *Reader) userAssignment(ctx context.Context, tx pgx.Tx, t Targets) (assignment, error) {
	row, _, err := db.Optional(r.q.GetUserAssignment(ctx, tx, sqlgen.GetUserAssignmentParams{UserID: t.User, ResourceGroupID: t.ResourceGroup}))
	if err != nil {
		return assignment{}, fmt.Errorf("read the user assignment: %w", err)
	}
	return assignment{row.SessionProfileID, row.ResourcePolicyID}, nil
}

func (r *Reader) domainAssignment(ctx context.Context, tx pgx.Tx, t Targets) (assignment, error) {
	row, _, err := db.Optional(r.q.GetDomainAssignment(ctx, tx, sqlgen.GetDomainAssignmentParams{DomainID: t.Domain, ResourceGroupID: t.ResourceGroup}))
	if err != nil {
		return assignment{}, fmt.Errorf("read the domain assignment: %w", err)
	}
	return assignment{row.SessionProfileID, row.ResourcePolicyID}, nil
}

// targetProfile is the profile of a target: the one linked to the resource group when there is
// one, else the profile of the target itself.
func targetProfile(assigned, own *entity.SessionProfileID) *entity.SessionProfileID {
	if assigned != nil {
		return assigned
	}
	return own
}

// add appends the profile of id to the list; a nil id adds none.
func (r *Reader) add(ctx context.Context, tx pgx.Tx, out *Result, id *entity.SessionProfileID) error {
	if id == nil {
		return nil
	}
	p, err := r.profile(ctx, tx, *id)
	if err != nil {
		return err
	}
	out.Profiles = append(out.Profiles, p)
	return nil
}

// profile reads one session profile with its slots and mounts.
func (r *Reader) profile(ctx context.Context, tx pgx.Tx, id entity.SessionProfileID) (sessionvalues.Profile, error) {
	row, err := r.q.GetSessionProfile(ctx, tx, id)
	if err != nil {
		return sessionvalues.Profile{}, fmt.Errorf("read the session profile: %w", err)
	}
	p := sessionvalues.Profile{ImageID: row.KernelImageID, SupplementaryGIDs: row.SupplementaryGids}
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
		m := sessionvalues.ClusterMode(row.ClusterMode.String)
		p.ClusterMode = &m
	}
	if row.InterpolationDelimiters != nil {
		var delims []sessionvalues.Delimiter
		if err := json.Unmarshal(row.InterpolationDelimiters, &delims); err != nil {
			return p, fmt.Errorf("read the delimiters of the session profile: %w", err)
		}
		p.Interpolation = &sessionvalues.Interpolation{Delimiters: delims}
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
		p.Environ = append(p.Environ, sessionvalues.EnvironInput{Key: k, Value: environ[k]})
	}
	slots, err := r.q.ListSessionProfileSlots(ctx, tx, id)
	if err != nil {
		return p, fmt.Errorf("read the slots of the session profile: %w", err)
	}
	for _, sl := range slots {
		p.Slots = append(p.Slots, sessionvalues.SlotInput{SlotName: sl.SlotName, Quantity: sl.Quantity})
	}
	mounts, err := r.q.ListSessionProfileMounts(ctx, tx, id)
	if err != nil {
		return p, fmt.Errorf("read the mounts of the session profile: %w", err)
	}
	for _, m := range mounts {
		mi := sessionvalues.MountInput{VFolderID: m.VfolderID}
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

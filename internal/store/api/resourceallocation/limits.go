package resourceallocationstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/resourceallocation/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// defaultUnlimited is the value of default_for_unspecified that leaves a slot with no limit.
const defaultUnlimited = "UNLIMITED"

// EffectiveLimits computes what the acting user can assign in the project and the resource
// group. The caller needs the READ of the project.
func (s *Store) EffectiveLimits(ctx context.Context, in resourceallocation.LimitsInput) (resourceallocation.EffectiveLimits, error) {
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return resourceallocation.EffectiveLimits{}, errcode.NewEntity(resourceallocation.Type(), errcode.Read, errcode.Unauthorized)
	}
	in.UserID = &user.ID
	return pipeline.Read(ctx, s.env, limitsRead{s: s, in: in,
		req: rbac.SingleRequirement{Op: resourceallocation.EffectiveLimitsOperation(), ID: in.ProjectID.Runtime()}})
}

// AdminEffectiveLimits computes what the user named can assign in the project and the resource
// group. Only a superadmin may run it.
func (s *Store) AdminEffectiveLimits(ctx context.Context, in resourceallocation.LimitsInput) (resourceallocation.EffectiveLimits, error) {
	if in.UserID == nil {
		return resourceallocation.EffectiveLimits{}, resourceallocation.Invalid(errcode.Read, "a user is required")
	}
	return pipeline.Read(ctx, s.env, limitsRead{s: s, in: in,
		req: rbac.SuperadminRequirement{Op: resourceallocation.AdminEffectiveLimitsOperation()}})
}

type limitsRead struct {
	s   *Store
	in  resourceallocation.LimitsInput
	req rbac.Requirement
}

func (r limitsRead) Requirement() rbac.Requirement { return r.req }

func (limitsRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r limitsRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (resourceallocation.EffectiveLimits, error) {
	return r.s.effective(ctx, tx, r.in)
}

// PresetAvailabilities lists the presets of the resource group and the presets that have no
// resource group, and whether the effective limits of the acting user allow each one. The
// caller needs the READ of the project.
func (s *Store) PresetAvailabilities(ctx context.Context, in resourceallocation.LimitsInput) ([]resourceallocation.PresetAvailability, error) {
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return nil, errcode.NewEntity(resourceallocation.Type(), errcode.Read, errcode.Unauthorized)
	}
	in.UserID = &user.ID
	return pipeline.Read(ctx, s.env, presetsRead{limitsRead: limitsRead{s: s, in: in,
		req: rbac.SingleRequirement{Op: resourceallocation.PresetAvailabilitiesOperation(), ID: in.ProjectID.Runtime()}}})
}

type presetsRead struct{ limitsRead }

func (r presetsRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]resourceallocation.PresetAvailability, error) {
	limits, err := r.s.effective(ctx, tx, r.in)
	if err != nil {
		return nil, err
	}
	group := r.in.ResourceGroupID
	presets, err := r.s.q.ListPresets(ctx, tx, &group)
	if err != nil {
		return nil, db.TranslateError(err, resourceallocation.Type(), errcode.Read)
	}
	ids := make([]uuid.UUID, len(presets))
	for i, p := range presets {
		ids[i] = p.ID.UUID()
	}
	rows, err := r.s.q.ListPresetSlots(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, resourceallocation.Type(), errcode.Read)
	}
	slots := make(map[entity.ResourcePresetID][]resourceallocation.SlotQuantity, len(presets))
	for _, row := range rows {
		slots[row.ResourcePresetID] = append(slots[row.ResourcePresetID], resourceallocation.SlotQuantity{SlotName: row.SlotName, Quantity: row.Quantity})
	}
	var maxPerNode []resourceallocation.SlotQuantity
	if limits.ResourceGroup != nil {
		maxPerNode = limits.ResourceGroup.MaxPerNode
	}
	out := make([]resourceallocation.PresetAvailability, len(presets))
	for i, p := range presets {
		a := resourceallocation.PresetAvailability{
			ID: p.ID, Name: p.Name, ResourceSlots: slots[p.ID], ResourceGroupID: p.ResourceGroupID,
			Available: resourceallocation.Fits(slots[p.ID], limits.Assignable, maxPerNode, true),
		}
		if p.SharedMemory.Valid {
			a.SharedMemory = &p.SharedMemory.Int64
		}
		out[i] = a
	}
	return out, nil
}

// effective reads the policies, the occupied quantities and the free resources, and merges
// them: the assignable quantity of a slot is the smallest of what is left in the user, the
// project and the domain, and what is free in the resource group.
func (s *Store) effective(ctx context.Context, tx pgx.Tx, in resourceallocation.LimitsInput) (resourceallocation.EffectiveLimits, error) {
	fail := func(err error) (resourceallocation.EffectiveLimits, error) {
		return resourceallocation.EffectiveLimits{}, db.TranslateError(err, resourceallocation.Type(), errcode.Read)
	}
	slots, err := s.q.ListSlotTypes(ctx, tx)
	if err != nil {
		return fail(err)
	}
	userPolicy, err := s.q.GetUserPolicy(ctx, tx, *in.UserID)
	if err != nil {
		return fail(err)
	}
	project, err := s.q.GetProjectPolicy(ctx, tx, in.ProjectID)
	if err != nil {
		return fail(err)
	}
	domainPolicy, err := s.q.GetDomainPolicy(ctx, tx, project.DomainID)
	if err != nil {
		return fail(err)
	}
	var out resourceallocation.EffectiveLimits
	if out.User, err = s.scopeUsage(ctx, tx, slots, scopeQuery{&userPolicy, func() ([]occupiedRow, error) {
		rows, err := s.q.OccupiedByUser(ctx, tx, in.UserID)
		return occupied(rows, err, func(r sqlgen.OccupiedByUserRow) occupiedRow { return occupiedRow(r) })
	}}); err != nil {
		return fail(err)
	}
	project1, err := s.scopeUsage(ctx, tx, slots, scopeQuery{project.ResourcePolicyID, func() ([]occupiedRow, error) {
		rows, err := s.q.OccupiedByProject(ctx, tx, in.ProjectID)
		return occupied(rows, err, func(r sqlgen.OccupiedByProjectRow) occupiedRow { return occupiedRow(r) })
	}})
	if err != nil {
		return fail(err)
	}
	out.Project = &project1
	if out.Domain, err = s.scopeUsage(ctx, tx, slots, scopeQuery{domainPolicy, func() ([]occupiedRow, error) {
		rows, err := s.q.OccupiedByDomain(ctx, tx, project.DomainID)
		return occupied(rows, err, func(r sqlgen.OccupiedByDomainRow) occupiedRow { return occupiedRow(r) })
	}}); err != nil {
		return fail(err)
	}
	group, err := s.groupUsage(ctx, tx, slots, in.ResourceGroupID)
	if err != nil {
		return fail(err)
	}
	out.ResourceGroup = &group
	free := make([]resourceallocation.Limit, len(group.Free))
	for i, f := range group.Free {
		free[i] = resourceallocation.Limit{SlotName: f.SlotName, Quantity: new(f.Quantity)}
	}
	out.Assignable = resourceallocation.Smallest(unlimited(slots), out.User.Assignable, project1.Assignable, out.Domain.Assignable, free)
	return out, nil
}

// occupiedRow is the quantity a scope occupies of one slot.
type occupiedRow struct {
	SlotName string
	Quantity string
}

// occupied converts the rows of a query of the occupied quantities.
func occupied[R any](rows []R, err error, conv func(R) occupiedRow) ([]occupiedRow, error) {
	if err != nil {
		return nil, err
	}
	out := make([]occupiedRow, len(rows))
	for i, r := range rows {
		out[i] = conv(r)
	}
	return out, nil
}

func unlimited(slots []string) []resourceallocation.Limit {
	out := make([]resourceallocation.Limit, len(slots))
	for i, name := range slots {
		out[i] = resourceallocation.Limit{SlotName: name}
	}
	return out
}

// scopeQuery is what scopeUsage reads for one scope: its resource policy and the query of the
// quantities its sessions occupy.
type scopeQuery struct {
	policy   *entity.ResourcePolicyID
	occupied func() ([]occupiedRow, error)
}

// scopeUsage reads the limits of the policy for each slot, the quantities the scope occupies,
// and what is left. A scope with no policy has no limit. A slot the policy does not list has
// the limit of default_for_unspecified: 0 for LIMITED, none for UNLIMITED.
func (s *Store) scopeUsage(ctx context.Context, tx pgx.Tx, slots []string, q scopeQuery) (resourceallocation.ScopeUsage, error) {
	policy, read := q.policy, q.occupied
	limits := unlimited(slots)
	if policy != nil {
		def, err := s.q.GetPolicyDefault(ctx, tx, *policy)
		if err != nil {
			return resourceallocation.ScopeUsage{}, err
		}
		rows, err := s.q.ListPolicyLimits(ctx, tx, *policy)
		if err != nil {
			return resourceallocation.ScopeUsage{}, err
		}
		set := make(map[string]string, len(rows))
		for _, r := range rows {
			set[r.SlotName] = r.Quantity
		}
		for i, name := range slots {
			switch q, ok := set[name]; {
			case ok:
				limits[i].Quantity = &q
			case def != defaultUnlimited:
				limits[i].Quantity = new("0")
			}
		}
	}
	rows, err := read()
	if err != nil {
		return resourceallocation.ScopeUsage{}, err
	}
	by := make(map[string]string, len(rows))
	for _, r := range rows {
		by[r.SlotName] = r.Quantity
	}
	used := make([]resourceallocation.SlotQuantity, len(slots))
	for i, name := range slots {
		q, ok := by[name]
		if !ok {
			q = "0"
		}
		used[i] = resourceallocation.SlotQuantity{SlotName: name, Quantity: q}
	}
	return resourceallocation.ScopeUsage{Limits: limits, Used: used, Assignable: resourceallocation.Remaining(limits, used)}, nil
}

// groupUsage reads the capacity, the used and the free quantities of the alive agents of the
// resource group that are schedulable, and the largest free quantity of one agent.
func (s *Store) groupUsage(ctx context.Context, tx pgx.Tx, slots []string, id entity.ResourceGroupID) (resourceallocation.GroupUsage, error) {
	rows, err := s.q.GroupUsage(ctx, tx, id)
	if err != nil {
		return resourceallocation.GroupUsage{}, err
	}
	by := make(map[string]sqlgen.GroupUsageRow, len(rows))
	for _, r := range rows {
		by[r.SlotName] = r
	}
	var out resourceallocation.GroupUsage
	for _, name := range slots {
		r, ok := by[name]
		if !ok {
			r = sqlgen.GroupUsageRow{SlotName: name, Capacity: "0", Used: "0", Free: "0", MaxPerNode: "0"}
		}
		out.Capacity = append(out.Capacity, resourceallocation.SlotQuantity{SlotName: name, Quantity: r.Capacity})
		out.Used = append(out.Used, resourceallocation.SlotQuantity{SlotName: name, Quantity: r.Used})
		out.Free = append(out.Free, resourceallocation.SlotQuantity{SlotName: name, Quantity: r.Free})
		out.MaxPerNode = append(out.MaxPerNode, resourceallocation.SlotQuantity{SlotName: name, Quantity: r.MaxPerNode})
	}
	return out, nil
}

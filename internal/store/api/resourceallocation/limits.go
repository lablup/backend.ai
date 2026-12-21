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
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/resourceallocation/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// defaultUnlimited is the value of default_for_unspecified that leaves a slot with no limit.
const defaultUnlimited = "UNLIMITED"

// EffectiveLimits computes what the acting user can assign in the project and the resource
// group. The caller needs the READ of the project; the breakdown of the project is for a
// superadmin, a monitor and a user with the READ of its sessions.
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
	domain, usable, err := r.s.checkUsable(ctx, tx, r.in)
	if err != nil || !usable {
		return resourceallocation.EffectiveLimits{}, err
	}
	return r.s.effective(ctx, tx, r.in, domain)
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
	domain, usable, err := r.s.checkUsable(ctx, tx, r.in)
	if err != nil {
		return nil, err
	}
	if !usable {
		return nil, errUnusable()
	}
	limits, err := r.s.effective(ctx, tx, r.in, domain)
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

// errUnusable is the error of a caller that needs a usable resource group.
func errUnusable() error {
	return errcode.NewEntity(resourceallocation.Type(), errcode.Read, errcode.NotFound).
		WithMsg("the resource group is not active or not assigned to the project and its domain, or the user is not a member of the project")
}

// checkUsable reads the domain of the project and whether the resource group is usable: it is
// active, is assigned to both the project and its domain, and the user is a member of the
// project. A project, a resource group or a user that does not exist is not found; a group that
// exists and is not usable is reported as not usable with no error.
func (s *Store) checkUsable(ctx context.Context, tx pgx.Tx, in resourceallocation.LimitsInput) (entity.DomainID, bool, error) {
	fail := func(err error) (entity.DomainID, bool, error) {
		return entity.DomainID{}, false, db.TranslateError(err, resourceallocation.Type(), errcode.Read)
	}
	domain, err := s.q.GetProjectDomain(ctx, tx, in.ProjectID)
	if err != nil {
		return fail(err)
	}
	usable, err := s.q.IsResourceGroupUsable(ctx, tx, sqlgen.IsResourceGroupUsableParams{
		ProjectID: in.ProjectID, DomainID: domain, UserID: in.UserID.UUID(), ResourceGroupID: in.ResourceGroupID,
	})
	if err != nil {
		return fail(err)
	}
	if usable.Valid && usable.Bool {
		return domain, true, nil
	}
	exist, err := s.q.ResourceGroupAndUserExist(ctx, tx, sqlgen.ResourceGroupAndUserExistParams{ResourceGroupID: in.ResourceGroupID, UserID: *in.UserID})
	if err != nil {
		return fail(err)
	}
	if !exist.ResourceGroupExists || !exist.UserExists {
		return entity.DomainID{}, false, errcode.NewEntity(resourceallocation.Type(), errcode.Read, errcode.NotFound).
			WithMsg("the resource group or the user does not exist")
	}
	return domain, false, nil
}

// effective reads the policies, the occupied quantities and the free resources of a usable
// resource group, and merges them: the assignable quantity of a slot is the smallest of what is
// left in the six policies of the user, the project and the domain (each one's own and its
// assignment to the resource group) and what is free in the resource group.
func (s *Store) effective(ctx context.Context, tx pgx.Tx, in resourceallocation.LimitsInput, domain entity.DomainID) (resourceallocation.EffectiveLimits, error) {
	fail := func(err error) (resourceallocation.EffectiveLimits, error) {
		return resourceallocation.EffectiveLimits{}, db.TranslateError(err, resourceallocation.Type(), errcode.Read)
	}
	slots, err := s.q.ListSlotTypes(ctx, tx)
	if err != nil {
		return fail(err)
	}
	policies, err := s.q.ListApplicablePolicies(ctx, tx, sqlgen.ListApplicablePoliciesParams{
		UserID: *in.UserID, GroupID: in.ResourceGroupID, ProjectID: in.ProjectID, DomainID: domain,
	})
	if err != nil {
		return fail(err)
	}
	var out resourceallocation.EffectiveLimits
	user, project, domainUsage := &out.User, new(resourceallocation.ScopeUsage), &out.Domain
	scopes := []struct {
		name string
		into *resourceallocation.ScopeUsage
		id   uuid.UUID
	}{
		{scopeUser, user, in.UserID.UUID()},
		{scopeProject, project, in.ProjectID.UUID()},
		{scopeDomain, domainUsage, domain.UUID()},
	}
	assignable := [][]resourceallocation.Limit{unlimited(slots)}
	for _, sc := range scopes {
		var mine []sqlgen.ListApplicablePoliciesRow
		for _, p := range policies {
			if p.Scope == sc.name {
				mine = append(mine, p)
			}
		}
		if *sc.into, err = s.scopeUsage(ctx, tx, slots, scopeQuery{policies: mine, kind: sc.name, id: sc.id, group: in.ResourceGroupID}); err != nil {
			return fail(err)
		}
		assignable = append(assignable, sc.into.Assignable)
	}
	visible, err := s.projectVisible(ctx, tx, in.ProjectID)
	if err != nil {
		return resourceallocation.EffectiveLimits{}, err
	}
	if visible {
		out.Project = project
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
	out.Assignable = resourceallocation.Smallest(append(assignable, free)...)
	return out, nil
}

// The scopes of a resource policy, as ListApplicablePolicies names them.
const (
	scopeUser    = "user"
	scopeProject = "project"
	scopeDomain  = "domain"
)

// projectVisible reports whether the acting user sees the quantities of the project: a
// superadmin, a monitor and a user with the READ of the sessions in the project do.
func (s *Store) projectVisible(ctx context.Context, tx pgx.Tx, id entity.ProjectID) (bool, error) {
	d, err := s.env.Gate.ScopeEach(ctx, tx, resourceallocation.ScopedAggregateOperation(), []entity.RuntimeID{id.Runtime()})
	if err != nil {
		return false, err
	}
	return len(d.Allowed) == 1, nil
}

func unlimited(slots []string) []resourceallocation.Limit {
	out := make([]resourceallocation.Limit, len(slots))
	for i, name := range slots {
		out[i] = resourceallocation.Limit{SlotName: name}
	}
	return out
}

// scopeQuery is what scopeUsage reads for one scope: its policies, the arguments of the query
// of the quantities its sessions occupy, and the resource group of the policies of the
// assignment to the group.
type scopeQuery struct {
	policies []sqlgen.ListApplicablePoliciesRow
	kind     string
	id       uuid.UUID
	group    entity.ResourceGroupID
}

// policyUsage is the limits of one policy and the quantities it counts.
type policyUsage struct {
	limits []resourceallocation.Limit
	used   []resourceallocation.SlotQuantity
	left   []resourceallocation.Limit
}

// scopeUsage reads the limits of each policy of the scope, the quantities the policy counts,
// and what is left. A policy of the whole scope counts every session of the scope, and a
// policy of the assignment to the resource group the sessions of that group. For each slot the
// result shows the policy with the least left. A scope with no policy has no limit. A slot a
// policy does not list has the limit of default_for_unspecified: 0 for LIMITED, none for
// UNLIMITED, and a quantity of NULL is no limit.
func (s *Store) scopeUsage(ctx context.Context, tx pgx.Tx, slots []string, q scopeQuery) (resourceallocation.ScopeUsage, error) {
	whole, err := s.occupiedBy(ctx, tx, slots, occupiedScope{kind: q.kind, id: q.id})
	if err != nil {
		return resourceallocation.ScopeUsage{}, err
	}
	var candidates []policyUsage
	for _, p := range q.policies {
		limits, err := s.policyLimits(ctx, tx, slots, p.PolicyID)
		if err != nil {
			return resourceallocation.ScopeUsage{}, err
		}
		used := whole
		if p.PerGroup {
			if used, err = s.occupiedBy(ctx, tx, slots, occupiedScope{kind: q.kind, id: q.id, group: &q.group}); err != nil {
				return resourceallocation.ScopeUsage{}, err
			}
		}
		candidates = append(candidates, policyUsage{limits: limits, used: used, left: resourceallocation.Remaining(limits, used)})
	}
	if len(candidates) == 0 {
		candidates = []policyUsage{{limits: unlimited(slots), used: whole, left: unlimited(slots)}}
	}
	out := resourceallocation.ScopeUsage{
		Limits: make([]resourceallocation.Limit, len(slots)), Used: make([]resourceallocation.SlotQuantity, len(slots)),
		Assignable: make([]resourceallocation.Limit, len(slots)),
	}
	for i := range slots {
		best := candidates[0]
		for _, c := range candidates[1:] {
			if resourceallocation.Tighter(c.left[i], best.left[i]) {
				best = c
			}
		}
		out.Limits[i], out.Used[i], out.Assignable[i] = best.limits[i], best.used[i], best.left[i]
	}
	return out, nil
}

// policyLimits reads the limit of each slot in the policy.
func (s *Store) policyLimits(ctx context.Context, tx pgx.Tx, slots []string, policy entity.ResourcePolicyID) ([]resourceallocation.Limit, error) {
	def, err := s.q.GetPolicyDefault(ctx, tx, policy)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListPolicyLimits(ctx, tx, policy)
	if err != nil {
		return nil, err
	}
	set := make(map[string]sqlgen.ListPolicyLimitsRow, len(rows))
	for _, r := range rows {
		set[r.SlotName] = r
	}
	limits := unlimited(slots)
	for i, name := range slots {
		switch r, ok := set[name]; {
		case ok && r.Limited:
			limits[i].Quantity = &r.Quantity
		case ok:
		case def != defaultUnlimited:
			limits[i].Quantity = new("0")
		}
	}
	return limits, nil
}

// occupiedScope is the sessions an occupied quantity counts: those of the user, the project or
// the domain (kind) with the id, in the resource group when it is set.
type occupiedScope struct {
	kind  string
	id    uuid.UUID
	group *entity.ResourceGroupID
}

// occupiedBy reads the quantity of each slot that the sessions in the holding states occupy.
func (s *Store) occupiedBy(ctx context.Context, tx pgx.Tx, slots []string, sc occupiedScope) ([]resourceallocation.SlotQuantity, error) {
	holding := holdingStates()
	user := entity.NewID[entity.UserKind](sc.id)
	var rows []occupiedRow
	var err error
	switch {
	case sc.kind == scopeUser && sc.group == nil:
		rows, err = occupiedRows(s.q.OccupiedByUser(ctx, tx, sqlgen.OccupiedByUserParams{Holding: holding, UserID: &user}))
	case sc.kind == scopeUser:
		rows, err = occupiedRows(s.q.OccupiedByUserInGroup(ctx, tx, sqlgen.OccupiedByUserInGroupParams{Holding: holding, UserID: &user, GroupID: *sc.group}))
	case sc.kind == scopeProject && sc.group == nil:
		rows, err = occupiedRows(s.q.OccupiedByProject(ctx, tx, sqlgen.OccupiedByProjectParams{Holding: holding, ProjectID: entity.NewID[entity.ProjectKind](sc.id)}))
	case sc.kind == scopeProject:
		rows, err = occupiedRows(s.q.OccupiedByProjectInGroup(ctx, tx, sqlgen.OccupiedByProjectInGroupParams{Holding: holding, ProjectID: entity.NewID[entity.ProjectKind](sc.id), GroupID: *sc.group}))
	case sc.group == nil:
		rows, err = occupiedRows(s.q.OccupiedByDomain(ctx, tx, sqlgen.OccupiedByDomainParams{Holding: holding, DomainID: entity.NewID[entity.DomainKind](sc.id)}))
	default:
		rows, err = occupiedRows(s.q.OccupiedByDomainInGroup(ctx, tx, sqlgen.OccupiedByDomainInGroupParams{Holding: holding, DomainID: entity.NewID[entity.DomainKind](sc.id), GroupID: *sc.group}))
	}
	if err != nil {
		return nil, err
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
	return used, nil
}

// occupiedRow is the quantity of one slot; every occupied query returns rows of this shape.
type occupiedRow struct {
	SlotName string
	Quantity string
}

func occupiedRows[R ~struct {
	SlotName string
	Quantity string
}](rows []R, err error) ([]occupiedRow, error) {
	if err != nil {
		return nil, err
	}
	out := make([]occupiedRow, len(rows))
	for i, r := range rows {
		out[i] = occupiedRow(r)
	}
	return out, nil
}

// holdingStates are the states of a session that counts against the limits of a policy.
func holdingStates() []string {
	states := session.HoldingStates()
	out := make([]string, len(states))
	for i, st := range states {
		out[i] = string(st)
	}
	return out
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

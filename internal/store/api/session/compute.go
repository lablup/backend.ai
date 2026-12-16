package sessionstore

import (
	"context"
	"fmt"
	"math/big"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// ComputeSchedule decides whether each kernel of a session that would be created fits the
// agents of the resource group, without creating it. The kernels take the image and the slots
// the request gives or the profiles of the resource group supply, and the agents are those the
// worker places on, picked with the same rule (session.Placement). The caller needs the create
// permission of the session in the project.
func (s *Store) ComputeSchedule(ctx context.Context, in session.ComputeInput) ([]session.KernelFit, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	return pipeline.Read(ctx, s.std.Pipeline, computeRead{s: s, in: in})
}

// computeRead is the read of ComputeSchedule.
type computeRead struct {
	s  *Store
	in session.ComputeInput
}

func (r computeRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: session.ComputeScheduleOperation(), Scopes: []entity.RuntimeID{r.in.ProjectID.Runtime()}}
}

func (computeRead) ReadTarget() db.ReadTarget { return db.ReadPrimary }

func (r computeRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]session.KernelFit, error) {
	c, err := r.s.settleCompute(ctx, tx, r.in)
	if err != nil {
		return nil, err
	}
	placement, err := r.s.placement(ctx, tx, r.in)
	if err != nil {
		return nil, err
	}
	policy := c.defaults.AgentSelectionPolicy
	if r.in.AgentSelectionPolicy != nil {
		policy = *r.in.AgentSelectionPolicy
	}
	kernels := make([]session.FitKernel, len(c.plan.Groups))
	out := make([]session.KernelFit, len(c.plan.Groups))
	for i, g := range c.plan.Groups {
		demand := session.Quantities{}
		for _, slot := range g.Resources {
			q, ok := new(big.Rat).SetString(slot.Quantity)
			if !ok {
				return nil, errcode.NewEntity(session.Type(), errcode.Read, errcode.InvalidInput).WithMsg(fmt.Sprintf("the quantity of %s is not a decimal number", slot.SlotName))
			}
			demand[slot.SlotName] = q
		}
		arch := c.images[g.ImageID].Architecture
		kernels[i] = session.FitKernel{Demand: demand, Architecture: arch}
		out[i] = session.KernelFit{Resources: g.Resources, Architecture: arch}
	}
	only := policy == session.AgentStrict && len(r.in.DesignatedAgents) > 0
	fits, err := session.Fit(placement, r.in.ClusterMode, only, kernels)
	if err != nil {
		return nil, err
	}
	for i, f := range fits {
		out[i].Success = f.Success
		out[i].RequiredReduction = slotOrder(c.plan.Groups[i].Resources, f.Shortfall)
	}
	return out, nil
}

// slotOrder lists the shortfall in the order of the slots the kernel asked.
func slotOrder(asked []session.SlotInput, short session.Quantities) []session.SlotInput {
	var out []session.SlotInput
	for _, a := range asked {
		if q, ok := short[a.SlotName]; ok {
			out = append(out, session.SlotInput{SlotName: a.SlotName, Quantity: q.FloatString(slotScale)})
		}
	}
	return out
}

// slotScale is the number of decimals a quantity of a slot is written with.
const slotScale = 6

// computed is what a schedule computation settled: the plan of the kernels and the defaults of
// the resource group.
type computed struct {
	created
	defaults session.Defaults
}

// settleCompute resolves the kernels of the request the way a create does: the profiles of the
// resource group, the project and the domain fill the image and the slots the request leaves
// out, and the image and the slots must exist. It checks no policy.
func (s *Store) settleCompute(ctx context.Context, tx pgx.Tx, in session.ComputeInput) (computed, error) {
	op := errcode.Read
	bad := func(msg string) error {
		return errcode.NewEntity(session.Type(), op, errcode.InvalidInput).WithMsg(msg)
	}
	project, err := s.q.GetCreateProject(ctx, tx, in.ProjectID)
	if err != nil {
		return computed{}, db.TranslateError(err, entity.ProjectKind{}.Type(), op)
	}
	rg, err := s.q.GetCreateResourceGroup(ctx, tx, in.ResourceGroupID)
	if err != nil {
		return computed{}, db.TranslateError(err, entity.ResourceGroupKind{}.Type(), op)
	}
	usable, err := s.q.IsResourceGroupOfProject(ctx, tx, sqlgen.IsResourceGroupOfProjectParams{
		ProjectID: in.ProjectID, ResourceGroupID: in.ResourceGroupID, DomainID: project.DomainID,
	})
	if err != nil {
		return computed{}, db.TranslateError(err, session.Type(), op)
	}
	if !usable.Valid || !usable.Bool {
		return computed{}, bad("the resource group is not usable")
	}
	domain, err := s.q.GetCreateDomain(ctx, tx, project.DomainID)
	if err != nil {
		return computed{}, db.TranslateError(err, entity.DomainKind{}.Type(), op)
	}
	c := computed{created: created{projectID: in.ProjectID, domainID: project.DomainID, resourceGroup: in.ResourceGroupID}}
	assigns, err := s.assignments(ctx, tx, c.created)
	if err != nil {
		return c, err
	}
	profiles, err := s.profiles(ctx, tx, []*entity.SessionProfileID{
		targetProfile(assigns.profiles.project, project.SessionProfileID), nil,
		targetProfile(assigns.profiles.domain, domain.SessionProfileID), rg.SessionProfileID,
	}, session.Profile{})
	if err != nil {
		return c, err
	}
	c.defaults = groupDefaults(rg)
	groups := make([]session.KernelGroupInput, len(in.Kernels))
	for i, k := range in.Kernels {
		groups[i] = session.KernelGroupInput{Role: session.MainRole, ImageID: k.ImageID, Resources: k.Resources}
		if i > 0 {
			groups[i].Role = fmt.Sprintf("sub%d", i)
		}
	}
	c.plan, err = session.CreateInput{ProjectID: in.ProjectID, KernelGroups: groups, ClusterMode: &in.ClusterMode}.Resolve(c.defaults, profiles, "compute")
	if err != nil {
		return c, err
	}
	if err := s.settleSlots(ctx, tx, &c.created); err != nil {
		return c, err
	}
	if err := s.settleImages(ctx, tx, &c.created); err != nil {
		return c, err
	}
	return c, nil
}

// placement reads the agents of the resource group and their free quantity, keyed by the name of
// the slot.
func (s *Store) placement(ctx context.Context, tx pgx.Tx, in session.ComputeInput) (session.Placement, error) {
	wrap := func(err error) error { return db.TranslateError(err, session.Type(), errcode.Read) }
	agents, err := s.q.ComputeAgents(ctx, tx, in.ResourceGroupID)
	if err != nil {
		return session.Placement{}, wrap(err)
	}
	designated := make(map[entity.AgentID]bool, len(in.DesignatedAgents))
	for _, id := range in.DesignatedAgents {
		designated[id] = true
	}
	ids := make([]uuid.UUID, len(agents))
	nodes := make([]session.PlacementNode, len(agents))
	at := make(map[entity.AgentID]int, len(agents))
	for i, a := range agents {
		ids[i], at[a.ID] = a.ID.UUID(), i
		nodes[i] = session.PlacementNode{ID: a.ID.UUID(), Architecture: a.Architecture, Designated: designated[a.ID], Free: session.Quantities{}}
	}
	free, err := s.q.ComputeAgentFree(ctx, tx, ids)
	if err != nil {
		return session.Placement{}, wrap(err)
	}
	for _, f := range free {
		q, ok := new(big.Rat).SetString(f.Free)
		if !ok {
			return session.Placement{}, fmt.Errorf("the free quantity %q is not a decimal number", f.Free)
		}
		nodes[at[f.AgentID]].Free[f.SlotName] = q
	}
	return session.Placement{Nodes: nodes}, nil
}

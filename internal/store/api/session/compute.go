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
	"github.com/lablup/backend.ai/internal/domain/requestctx"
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

// ReadTarget is the standby: the free quantity of the agents of a dry run may be a little old,
// as the answer is for a session that is not created yet.
func (computeRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r computeRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]session.KernelFit, error) {
	res, err := r.compute(ctx, tx)
	return res.kernels, err
}

// computation is the answer of a schedule computation and the outcomes of the fit behind it.
type computation struct {
	kernels  []session.KernelFit
	outcomes []session.FitOutcome
}

func (r computeRead) compute(ctx context.Context, tx pgx.Tx) (computation, error) {
	var none computation
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return none, errcode.NewEntity(session.Type(), errcode.Read, errcode.Unauthorized)
	}
	groups := make([]session.KernelGroupInput, len(r.in.Kernels))
	for i, k := range r.in.Kernels {
		groups[i] = session.KernelGroupInput{Role: session.MainRole, ImageID: k.ImageID, Resources: k.Resources, DeviceModelID: k.DeviceModelID}
		if i > 0 {
			groups[i].Role = fmt.Sprintf("sub%d", i)
		}
	}
	c, err := r.s.resolve(ctx, tx, resolveSpec{user: user.ID, in: session.CreateInput{
		ProjectID: r.in.ProjectID, KernelGroups: groups, ClusterMode: &r.in.ClusterMode,
		ResourceGroupID: &r.in.ResourceGroupID, AgentSelectionPolicy: r.in.AgentSelectionPolicy,
	}})
	if err != nil {
		return none, asRead(err)
	}
	if err := r.s.checkDeviceModels(ctx, tx, c); err != nil {
		return none, asRead(err)
	}
	if err := r.s.checkDesignated(ctx, tx, r.in); err != nil {
		return none, err
	}
	placement, err := r.s.placement(ctx, tx, r.in)
	if err != nil {
		return none, err
	}
	kernels := make([]session.FitKernel, len(c.plan.Groups))
	out := make([]session.KernelFit, len(c.plan.Groups))
	for i, g := range c.plan.Groups {
		demand := session.Quantities{}
		for _, slot := range g.Resources {
			q, ok := new(big.Rat).SetString(slot.Quantity)
			if !ok {
				return none, errcode.NewEntity(session.Type(), errcode.Read, errcode.InvalidInput).WithMsg(fmt.Sprintf("the quantity of %s is not a decimal number", slot.SlotName))
			}
			demand[slot.SlotName] = roundToScale(q)
		}
		arch := c.images[g.ImageID].Architecture
		kernels[i] = session.FitKernel{Demand: demand, Architecture: arch, Devices: g.CudaDevices, DeviceModelID: g.DeviceModelID}
		out[i] = session.KernelFit{Resources: g.Resources, Architecture: arch}
	}
	only := c.plan.AgentSelectionPolicy == session.AgentStrict && len(r.in.DesignatedAgents) > 0
	fits, err := session.Fit(placement, r.in.ClusterMode, only, kernels)
	if err != nil {
		return none, err
	}
	for i, f := range fits {
		out[i].Success = f.Success
		out[i].DeviceModelID, out[i].RequiredDeviceReduction = f.DeviceModelID, f.DeviceShort
		out[i].RequiredReduction = slotOrder(c.plan.Groups[i].Resources, f.Shortfall)
	}
	return computation{kernels: out, outcomes: fits}, nil
}

// slotOrder lists the shortfall in the order of the slots the kernel asked.
func slotOrder(asked []session.SlotInput, short session.Quantities) []session.SlotInput {
	var out []session.SlotInput
	for _, a := range asked {
		if q, ok := short[a.SlotName]; ok {
			out = append(out, session.SlotInput{SlotName: a.SlotName, Quantity: q.FloatString(slotScale)})
		}
	}
	if q, ok := short[session.ShortCudaDevices]; ok {
		out = append(out, session.SlotInput{SlotName: session.ShortCudaDevices, Quantity: q.FloatString(slotScale)})
	}
	return out
}

// slotScale is the number of decimals a quantity of a slot has in the database (numeric(24,6)).
const slotScale = 6

// roundToScale rounds a requested quantity to slotScale decimals, as the database does when the
// worker reads what the create wrote, so the answer is the one the worker gives.
func roundToScale(q *big.Rat) *big.Rat {
	r, _ := new(big.Rat).SetString(q.FloatString(slotScale))
	return r
}

// asRead gives an error of the shared resolve the operation of this read.
func asRead(err error) error {
	if e, ok := err.(*errcode.Error); ok {
		c := *e
		c.Operation = errcode.Read
		return &c
	}
	return err
}

// checkDesignated refuses a designated agent that is not an agent of the resource group, as a
// create does.
func (s *Store) checkDesignated(ctx context.Context, tx pgx.Tx, in session.ComputeInput) error {
	if len(in.DesignatedAgents) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(in.DesignatedAgents))
	for i, a := range in.DesignatedAgents {
		ids[i] = a.UUID()
	}
	unique := uniqueUUIDs(ids)
	n, err := s.q.CountAgentsOfResourceGroup(ctx, tx, sqlgen.CountAgentsOfResourceGroupParams{Ids: unique, ResourceGroupID: in.ResourceGroupID})
	if err != nil {
		return db.TranslateError(err, session.Type(), errcode.Read)
	}
	if int(n) != len(unique) {
		return errcode.NewEntity(session.Type(), errcode.Read, errcode.InvalidInput).WithMsg("an agent is not an agent of the resource group")
	}
	return nil
}

// placement reads the agents of the resource group, their free quantity, keyed by the name of
// the slot, and their devices.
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
	agentIDs := make([]entity.AgentID, len(agents))
	nodes := make([]session.PlacementNode, len(agents))
	at := make(map[entity.AgentID]int, len(agents))
	for i, a := range agents {
		ids[i], agentIDs[i], at[a.ID] = a.ID.UUID(), a.ID, i
		nodes[i] = session.PlacementNode{ID: a.ID.UUID(), Architecture: a.Architecture, Designated: designated[a.ID], Free: session.Quantities{}}
	}
	free, err := s.q.ComputeAgentFree(ctx, tx, ids)
	if err != nil {
		return session.Placement{}, wrap(err)
	}
	devices, err := s.devices.Agents(ctx, tx, agentIDs)
	if err != nil {
		return session.Placement{}, asRead(err)
	}
	for _, a := range devices {
		if len(a.Devices) > 0 {
			nodes[at[a.ID]].GPU = newNodeGPU(a)
		}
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

package session

import (
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// ComputeKernel is the request of one kernel of a schedule computation: the image and the slots
// of the request, or what the profiles of the resource group supply.
type ComputeKernel struct {
	ImageID   *entity.ImageID
	Resources []SlotInput
}

// ComputeInput is the input of a schedule computation: where a session would be created and
// what its kernels ask.
type ComputeInput struct {
	ProjectID            entity.ProjectID
	ResourceGroupID      entity.ResourceGroupID
	ClusterMode          ClusterMode
	AgentSelectionPolicy *AgentSelectionPolicy
	DesignatedAgents     []entity.AgentID
	Kernels              []ComputeKernel
}

// Validate checks what the input alone shows.
func (in ComputeInput) Validate() error {
	op := errcode.Read
	if len(in.Kernels) < 1 || len(in.Kernels) > MaxClusterSize {
		return invalid(op, fmt.Sprintf("%d kernels, out of 1 to %d", len(in.Kernels), MaxClusterSize))
	}
	if in.ClusterMode != SingleNode && in.ClusterMode != MultiNode {
		return invalid(op, "the cluster mode is single-node or multi-node")
	}
	if len(in.DesignatedAgents) > MaxBulkItems {
		return invalid(op, fmt.Sprintf("%d designated agents, over the limit %d", len(in.DesignatedAgents), MaxBulkItems))
	}
	return nil
}

// KernelFit is the outcome of one kernel of a schedule computation.
type KernelFit struct {
	// Resources are the slots of the kernel after the defaults.
	Resources    []SlotInput
	Architecture string
	Success      bool
	// RequiredReduction is, when the kernel does not fit, how much of each slot to take off to
	// fit the node closest to fitting; empty when no slot is short.
	RequiredReduction []SlotInput
}

// FitKernel is a kernel to place: the quantity of each slot, keyed by the slot name, the
// architecture of its image and the number of whole devices it asks for.
type FitKernel struct {
	Demand       Quantities
	Architecture string
	Devices      int32
}

// request is the request of the kernels placed on one node together.
func request(kernels []FitKernel, archs []string, onlyDesignated bool) PlacementRequest {
	all := make([]Quantities, len(kernels))
	req := PlacementRequest{Architectures: archs, OnlyDesignated: onlyDesignated}
	for i, k := range kernels {
		all[i] = k.Demand
		req.Devices += k.Devices
		if mem := k.Demand[SlotCudaMem]; k.Devices == 0 && mem != nil && mem.Sign() > 0 && (req.Share == nil || mem.Cmp(req.Share) > 0) {
			req.Share = mem
		}
	}
	req.Demand = SumQuantities(all...)
	return req
}

// Fit decides whether each kernel fits the nodes with the rule of Placement, without writing.
// A single-node session needs one node for all of its kernels together, so the kernels fit or
// fail together. A multi-node session places the kernels one after another, each on the first
// node that has room, and a kernel that finds none leaves the free quantity as it was. When no
// node is eligible for a kernel (none of the architecture, none designated) the whole request
// is a conflict, as no change of the quantity can fix it.
func Fit(p Placement, mode ClusterMode, onlyDesignated bool, kernels []FitKernel) ([]FitOutcome, error) {
	if mode == SingleNode {
		var archs []string
		for _, k := range kernels {
			if !slices.Contains(archs, k.Architecture) {
				archs = append(archs, k.Architecture)
			}
		}
		out, err := fitOne(p, request(kernels, archs, onlyDesignated))
		if err != nil {
			return nil, err
		}
		res := make([]FitOutcome, len(kernels))
		for i := range res {
			res[i] = out
		}
		return res, nil
	}
	res := make([]FitOutcome, len(kernels))
	for i, k := range kernels {
		req := request([]FitKernel{k}, []string{k.Architecture}, onlyDesignated)
		out, err := fitOne(p, req)
		if err != nil {
			return nil, err
		}
		if out.Success {
			p.Reserve(out.Node, req)
		}
		res[i] = out
	}
	return res, nil
}

// FitOutcome is whether a request fits, and when it does not, the shortfall.
type FitOutcome struct {
	Success   bool
	Shortfall Quantities
	// Node is the node the request fits on.
	Node uuid.UUID
}

func fitOne(p Placement, req PlacementRequest) (FitOutcome, error) {
	if len(p.Eligible(req)) == 0 {
		return FitOutcome{}, errcode.NewEntity(Type(), errcode.Read, errcode.Conflict).
			WithMsg("no agent of the resource group can take the request: none is schedulable, alive, designated and of the architecture")
	}
	if n, ok := p.Pick(req); ok {
		return FitOutcome{Success: true, Node: n.ID}, nil
	}
	return FitOutcome{Shortfall: p.Shortfall(req)}, nil
}

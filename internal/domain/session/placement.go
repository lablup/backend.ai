package session

import (
	"bytes"
	"math/big"
	"slices"

	"github.com/google/uuid"
)

// Quantities is a quantity for each slot key. The key is the one the caller reads the quantities
// under, a slot name or a slot type id; a slot not in the map is zero.
type Quantities map[string]*big.Rat

// Placement is the rule that picks the node a request fits on. The compute schedule of the API
// answers with it. For a request with no GPU it is the rule of FindAgents of the worker, which
// placement_parity_test of the worker store checks.
type Placement struct {
	Nodes []PlacementNode
}

// PlacementNode is an agent that may take a request.
type PlacementNode struct {
	ID           uuid.UUID
	Architecture string
	// Designated is true for an agent the session names.
	Designated bool
	// Free is capacity less the prereserved, reserved and used quantity of each slot.
	Free Quantities
	// Devices is what the agent observes of its GPUs, nil for an agent that reports none.
	Devices *PlacementDevices
}

// PlacementDevices are the devices of an agent behind the slot cuda.mem.
type PlacementDevices struct {
	// Memory is the memory of one device in bytes.
	Memory *big.Rat
	// Shareable is the number of devices that several claims can share. A memory share is placed
	// only on a node with one.
	Shareable int32
	// Free is the number of devices no kernel holds.
	Free int32
}

// PlacementRequest is what to place on one node: the summed quantity of the kernels and the
// architectures they need.
type PlacementRequest struct {
	Demand        Quantities
	Architectures []string
	// OnlyDesignated leaves out the agents that are not designated: a strict policy of a session
	// that names agents.
	OnlyDesignated bool
	// Devices is the number of whole devices the kernels ask for together.
	Devices int32
	// Share is the largest cuda.mem a kernel that asks for memory asks for, nil when none does.
	Share *big.Rat
}

// ShortCudaDevices is the key of the shortfall of whole devices, which is no slot.
const ShortCudaDevices = "cuda_devices"

// Eligible returns the nodes the architecture and the designation allow, in the order of
// preference: the designated first, then by id.
func (p Placement) Eligible(req PlacementRequest) []PlacementNode {
	var out []PlacementNode
	for _, n := range p.Nodes {
		if req.OnlyDesignated && !n.Designated {
			continue
		}
		if slices.ContainsFunc(req.Architectures, func(a string) bool { return a != n.Architecture }) {
			continue
		}
		out = append(out, n)
	}
	slices.SortFunc(out, func(l, r PlacementNode) int {
		if l.Designated != r.Designated {
			if l.Designated {
				return -1
			}
			return 1
		}
		return bytes.Compare(l.ID[:], r.ID[:])
	})
	return out
}

// Pick returns the first eligible node whose free quantity covers the demand.
func (p Placement) Pick(req PlacementRequest) (PlacementNode, bool) {
	for _, n := range p.Eligible(req) {
		if len(n.Shortfall(req)) == 0 {
			return n, true
		}
	}
	return PlacementNode{}, false
}

// Shortfall returns, for the eligible node with the least total shortage, how much of each slot
// the demand is over its free quantity, the rule of `_missing_slots` of the dry run of main: the
// shortfall against the best fitting node. The node is the one with the least shortage of the
// slots, which is a count of devices apart from them: the shortage of devices decides between
// nodes with the same shortage of the slots. It is empty when a node covers the demand or no node is
// eligible.
func (p Placement) Shortfall(req PlacementRequest) Quantities {
	var best Quantities
	var bestTotal, bestDevices *big.Rat
	for _, n := range p.Eligible(req) {
		short := n.Shortfall(req)
		total := new(big.Rat)
		for slot, q := range short {
			if slot != ShortCudaDevices {
				total.Add(total, q)
			}
		}
		devices := ratOr(short[ShortCudaDevices])
		if bestTotal == nil || total.Cmp(bestTotal) < 0 || (total.Cmp(bestTotal) == 0 && devices.Cmp(bestDevices) < 0) {
			best, bestTotal, bestDevices = short, total, devices
		}
	}
	return best
}

// Shortfall returns how much of each slot the request is over the free quantity of the node.
// The GPU adds three rules for a node that reports devices: a memory share is at most the memory of
// one device (the excess is the shortfall of cuda.mem), a memory share needs a shareable device
// (a node with none gives it nothing, so the whole share is the shortfall of cuda.mem), and whole devices take the memory of one
// device each from cuda.mem and need that many free devices (the shortage is the shortfall of
// ShortCudaDevices). A node without devices has none to give.
func (n PlacementNode) Shortfall(req PlacementRequest) Quantities {
	out := Quantities{}
	for slot, want := range n.demand(req) {
		short := new(big.Rat).Sub(want, n.free(slot))
		if short.Sign() > 0 {
			out[slot] = short
		}
	}
	if d := n.Devices; d != nil && req.Share != nil {
		over := new(big.Rat).Sub(req.Share, d.Memory)
		if d.Shareable == 0 {
			over = new(big.Rat).Set(req.Share)
		}
		if over.Sign() > 0 {
			out[SlotCudaMem] = new(big.Rat).Add(over, ratOr(out[SlotCudaMem]))
		}
	}
	if req.Devices > 0 {
		have := int32(0)
		if n.Devices != nil {
			have = n.Devices.Free
		}
		if have < req.Devices {
			out[ShortCudaDevices] = big.NewRat(int64(req.Devices-have), 1)
		}
	}
	return out
}

// demand is the quantity the request takes of each slot of the node: whole devices add the
// memory of the devices to cuda.mem.
func (n PlacementNode) demand(req PlacementRequest) Quantities {
	if req.Devices == 0 || n.Devices == nil {
		return req.Demand
	}
	out := make(Quantities, len(req.Demand)+1)
	for slot, q := range req.Demand {
		out[slot] = q
	}
	taken := new(big.Rat).Mul(n.Devices.Memory, big.NewRat(int64(req.Devices), 1))
	out[SlotCudaMem] = taken.Add(taken, ratOr(req.Demand[SlotCudaMem]))
	return out
}

func (n PlacementNode) free(slot string) *big.Rat {
	if f, ok := n.Free[slot]; ok {
		return f
	}
	return new(big.Rat)
}

// Reserve takes the request off the free quantity of the node with the id, so the next pick sees
// what is left: the demand of the node, and the devices the request holds. It changes the
// quantities of the node of the placement only.
func (p *Placement) Reserve(id uuid.UUID, req PlacementRequest) {
	for i, n := range p.Nodes {
		if n.ID != id {
			continue
		}
		free := make(Quantities, len(n.Free))
		for slot, q := range n.Free {
			free[slot] = q
		}
		for slot, want := range n.demand(req) {
			free[slot] = new(big.Rat).Sub(n.free(slot), want)
		}
		p.Nodes[i].Free = free
		if n.Devices != nil {
			p.Nodes[i].Devices = &PlacementDevices{Memory: n.Devices.Memory, Shareable: n.Devices.Shareable, Free: max(0, n.Devices.Free-req.Devices)}
		}
	}
}

// SumQuantities adds the quantities of each slot.
func SumQuantities(list ...Quantities) Quantities {
	out := Quantities{}
	for _, q := range list {
		for slot, v := range q {
			if cur, ok := out[slot]; ok {
				out[slot] = new(big.Rat).Add(cur, v)
			} else {
				out[slot] = new(big.Rat).Set(v)
			}
		}
	}
	return out
}

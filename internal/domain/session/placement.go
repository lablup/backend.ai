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
// answers with it. It is the rule of FindAgent of the worker, which placement_parity_test of the
// worker store checks.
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
}

// PlacementRequest is what to place on one node: the summed quantity of the kernels and the
// architectures they need.
type PlacementRequest struct {
	Demand        Quantities
	Architectures []string
	// OnlyDesignated leaves out the agents that are not designated: a strict policy of a session
	// that names agents.
	OnlyDesignated bool
}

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
		if len(n.Shortfall(req.Demand)) == 0 {
			return n, true
		}
	}
	return PlacementNode{}, false
}

// Shortfall returns, for the eligible node with the least total shortage, how much of each slot
// the demand is over its free quantity, the rule of `_missing_slots` of the dry run of main: the
// shortfall against the best fitting node. It is empty when a node covers the demand or no node is
// eligible.
func (p Placement) Shortfall(req PlacementRequest) Quantities {
	var best Quantities
	var bestTotal *big.Rat
	for _, n := range p.Eligible(req) {
		short := n.Shortfall(req.Demand)
		total := new(big.Rat)
		for _, q := range short {
			total.Add(total, q)
		}
		if bestTotal == nil || total.Cmp(bestTotal) < 0 {
			best, bestTotal = short, total
		}
	}
	return best
}

// Shortfall returns how much of each slot the demand is over the free quantity of the node.
func (n PlacementNode) Shortfall(demand Quantities) Quantities {
	out := Quantities{}
	for slot, want := range demand {
		short := new(big.Rat).Sub(want, n.free(slot))
		if short.Sign() > 0 {
			out[slot] = short
		}
	}
	return out
}

func (n PlacementNode) free(slot string) *big.Rat {
	if f, ok := n.Free[slot]; ok {
		return f
	}
	return new(big.Rat)
}

// Reserve takes the demand off the free quantity of the node with the id, so the next pick sees
// what is left. It changes the quantities of the node of the placement only.
func (p *Placement) Reserve(id uuid.UUID, demand Quantities) {
	for i, n := range p.Nodes {
		if n.ID != id {
			continue
		}
		free := make(Quantities, len(n.Free))
		for slot, q := range n.Free {
			free[slot] = q
		}
		for slot, want := range demand {
			free[slot] = new(big.Rat).Sub(n.free(slot), want)
		}
		p.Nodes[i].Free = free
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

package session

import (
	"bytes"
	"math/big"
	"slices"

	"github.com/google/uuid"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
)

// Quantities is a quantity for each slot key. The key is the one the caller reads the quantities
// under, a slot name or a slot type id; a slot not in the map is zero.
type Quantities map[string]*big.Rat

// Placement is the rule that picks the node a request fits on. The compute schedule of the API
// answers with it. It is the rule of the placement of the worker: FindAgents for the slots
// apart from the GPU, which placement_parity_test of the worker store checks, and domain/gpufit
// for the GPU, behind NodeGPU.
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
	// GPU is the GPU of the agent, nil for an agent with no device.
	GPU NodeGPU
}

// NodeGPU is the GPU of a node. The store implements it with domain/gpufit, which the placement
// of the worker uses too.
type NodeGPU interface {
	// Place places the GPU of the kernels on the node: false when the devices or the free
	// cuda.mem do not meet them.
	Place(kernels []FitKernel, freeMemory *big.Rat) (GPUPlaced, bool)
	// Devices are the devices the shortfall of the kernels is measured against, nil when the
	// node has none the kernels can take.
	Devices(kernels []FitKernel) *PlacementDevices
	// Models are the device models of the node, nil among them for devices with no model name.
	Models() []*devicemodelentity.DeviceModelID
	// Short is the number of devices of the model the node is short of for the kernels.
	Short(model *devicemodelentity.DeviceModelID, kernels []FitKernel) int32
}

// GPUPlaced is where the GPU of the kernels of one request went.
type GPUPlaced struct {
	// Models are the device models of the kernels, nil for a kernel of no model.
	Models []*devicemodelentity.DeviceModelID
	// Memory is the cuda.mem they take.
	Memory *big.Rat
	// Left is the GPU of the node with what they take.
	Left NodeGPU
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
	// Kernels are the kernels of the request, read for their GPU.
	Kernels       []FitKernel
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

func (req PlacementRequest) asksGPU() bool {
	return slices.ContainsFunc(req.Kernels, FitKernel.asksGPU)
}

// Picked is the node a request goes on and where its GPU went.
type Picked struct {
	PlacementNode
	Placed GPUPlaced
}

// Pick returns the first eligible node whose free quantity covers the demand and whose GPU
// takes the GPU of the kernels.
func (p Placement) Pick(req PlacementRequest) (Picked, bool) {
	for _, n := range p.Eligible(req) {
		if placed, ok := n.fits(req); ok {
			return Picked{PlacementNode: n, Placed: placed}, true
		}
	}
	return Picked{}, false
}

// fits is the rule of one node. The cuda.mem of a GPU request follows the devices chosen, so it
// is checked with them.
func (n PlacementNode) fits(req PlacementRequest) (GPUPlaced, bool) {
	gpu := req.asksGPU()
	for slot, want := range req.Demand {
		if (!gpu || slot != SlotCudaMem) && want.Cmp(n.free(slot)) > 0 {
			return GPUPlaced{}, false
		}
	}
	if !gpu {
		return GPUPlaced{}, true
	}
	if n.GPU == nil {
		return GPUPlaced{}, false
	}
	return n.GPU.Place(req.Kernels, n.free(SlotCudaMem))
}

// DeviceShortage returns, for each device model the kernels may take, how many devices the
// eligible node that is the least short of it is short of. A model no kernel is short of is left
// out. The models are those the kernels ask for, and those of the eligible nodes when a kernel
// asks for none, in the order they are first seen.
func (p Placement) DeviceShortage(req PlacementRequest) []DeviceShortage {
	var models []*devicemodelentity.DeviceModelID
	add := func(m *devicemodelentity.DeviceModelID) {
		if !slices.ContainsFunc(models, func(o *devicemodelentity.DeviceModelID) bool { return sameModel(m, o) }) {
			models = append(models, m)
		}
	}
	nodes := p.Eligible(req)
	var whole int32
	var shares int32
	for _, k := range req.Kernels {
		if !k.asksGPU() {
			continue
		}
		whole += k.Devices
		if k.share() != nil {
			shares++
		}
		if k.DeviceModelID != nil {
			add(k.DeviceModelID)
			continue
		}
		for _, n := range nodes {
			if n.GPU != nil {
				for _, m := range n.GPU.Models() {
					add(m)
				}
			}
		}
	}
	var out []DeviceShortage
	for _, m := range models {
		least := int32(-1)
		for _, n := range nodes {
			short := whole + shares
			if n.GPU != nil {
				short = n.GPU.Short(m, req.Kernels)
			}
			if least < 0 || short < least {
				least = short
			}
		}
		if least > 0 {
			out = append(out, DeviceShortage{DeviceModelID: m, Devices: least})
		}
	}
	return out
}

func sameModel(a, b *devicemodelentity.DeviceModelID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// Shortfall returns, for the eligible node with the least total shortage, how much of each slot
// the demand is over its free quantity, the rule of `_missing_slots` of the dry run of main: the
// shortfall against the best fitting node. The node is the one with the least shortage of the
// slots, which is a count of devices apart from them: the shortage of devices decides between
// nodes with the same shortage of the slots. It is empty when a node covers the demand or no node is
// eligible. A GPU request measures against the nodes with a device it can take, when one has.
func (p Placement) Shortfall(req PlacementRequest) Quantities {
	var best Quantities
	var bestTotal, bestDevices *big.Rat
	nodes := p.Eligible(req)
	if req.asksGPU() {
		if with := slices.DeleteFunc(slices.Clone(nodes), func(n PlacementNode) bool { return n.devices(req) == nil }); len(with) > 0 {
			nodes = with
		}
	}
	for _, n := range nodes {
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
	devices := n.devices(req)
	for slot, want := range demand(req, devices) {
		short := new(big.Rat).Sub(want, n.free(slot))
		if short.Sign() > 0 {
			out[slot] = short
		}
	}
	if d := devices; d != nil && req.Share != nil {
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
		if devices != nil {
			have = devices.Free
		}
		if have < req.Devices {
			out[ShortCudaDevices] = big.NewRat(int64(req.Devices-have), 1)
		}
	}
	return out
}

func (n PlacementNode) devices(req PlacementRequest) *PlacementDevices {
	if n.GPU == nil {
		return nil
	}
	return n.GPU.Devices(req.Kernels)
}

// demand is the quantity the request takes of each slot of a node with the devices: whole devices
// add the memory of the devices to cuda.mem.
func demand(req PlacementRequest, devices *PlacementDevices) Quantities {
	if req.Devices == 0 || devices == nil {
		return req.Demand
	}
	out := make(Quantities, len(req.Demand)+1)
	for slot, q := range req.Demand {
		out[slot] = q
	}
	taken := new(big.Rat).Mul(devices.Memory, big.NewRat(int64(req.Devices), 1))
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
// what is left: the demand, with the cuda.mem and the devices the placement chose. It changes the
// node of the placement only.
func (p *Placement) Reserve(id uuid.UUID, req PlacementRequest, placed GPUPlaced) {
	for i, n := range p.Nodes {
		if n.ID != id {
			continue
		}
		free := make(Quantities, len(n.Free))
		for slot, q := range n.Free {
			free[slot] = q
		}
		for slot, want := range req.Demand {
			if !req.asksGPU() || slot != SlotCudaMem {
				free[slot] = new(big.Rat).Sub(n.free(slot), want)
			}
		}
		if placed.Memory != nil {
			free[SlotCudaMem] = new(big.Rat).Sub(n.free(SlotCudaMem), placed.Memory)
			p.Nodes[i].GPU = placed.Left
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

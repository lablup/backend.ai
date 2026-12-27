package session

import (
	"bytes"
	"cmp"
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
	// Lack is what the node lacks for the kernels, those of no model that fit nowhere counted on
	// the target model (domain/gpufit.Measure).
	Lack(target *devicemodelentity.DeviceModelID, kernels []FitKernel) GPULack
	// Models are the device models of the node, nil among them for devices with no model name.
	Models() []*devicemodelentity.DeviceModelID
}

// GPULack is what a node lacks for the GPU of some kernels.
type GPULack struct {
	// Memory is the cuda.mem the kernels take, with the devices the node does not have free.
	Memory *big.Rat
	// Over is what the memory shares no device holds are over what one device can give.
	Over *big.Rat
	// Short are the devices short per model, a memory share no device holds counted as one.
	Short []DeviceShortage
	// Whole is the number of whole devices among Short.
	Whole int32
	// Unmet is the number of kernels with no device of their model on the node.
	Unmet int32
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

// Shortfall returns what to take off a GPU or slot request that fits no eligible node: how much
// of each slot the demand is over the free quantity, and how many devices of each model are short.
//
// Both are of one measurement: a node and, when a kernel asks for no model, a model of the node
// for what those kernels do not get. The measurement is the first of the least short: the fewest
// kernels with no device of their model, then the least shortage of the slots (the rule of
// `_missing_slots` of the dry run of main), then the fewest whole devices. Its cuda.mem is the
// larger of the memory of the request over the free cuda.mem and of the shares over one device,
// and its ShortCudaDevices is the sum of its whole devices short, which the reductions list with
// one device for each share no device holds. When it lists devices and a kernel asks for no model,
// each other model is listed with its count in the first measurement for that model, and left out
// when that count is none. It lists none when it is short of no device. A kernel of no model on a
// node with no device has no model to list.
func (p Placement) Shortfall(req PlacementRequest) (Quantities, []DeviceShortage) {
	anyModel := slices.ContainsFunc(req.Kernels, func(k FitKernel) bool { return k.asksGPU() && k.DeviceModelID == nil })
	var all []shortfall
	for _, n := range p.Eligible(req) {
		targets := []*devicemodelentity.DeviceModelID{nil}
		if anyModel && n.GPU != nil && len(n.GPU.Models()) > 0 {
			targets = n.GPU.Models()
		}
		for _, target := range targets {
			s := n.shortfall(req, target)
			s.listed = !anyModel || n.GPU != nil && len(n.GPU.Models()) > 0
			all = append(all, s)
		}
	}
	if len(all) == 0 {
		return nil, nil
	}
	slices.SortStableFunc(all, shortfall.compare)
	best := all[0]
	if len(best.lack.Short) == 0 {
		return best.slots, nil
	}
	var devices []DeviceShortage
	for _, d := range best.lack.Short {
		if best.listed || d.DeviceModelID != nil {
			devices = append(devices, d)
		}
	}
	if !anyModel {
		return best.slots, devices
	}
	// The models seen, the listed ones of the best measurement among them.
	var seen []*devicemodelentity.DeviceModelID
	for _, d := range devices {
		seen = append(seen, d.DeviceModelID)
	}
	for _, s := range all {
		if !s.listed || slices.ContainsFunc(seen, func(m *devicemodelentity.DeviceModelID) bool { return sameModel(m, s.target) }) {
			continue
		}
		seen = append(seen, s.target)
		if i := slices.IndexFunc(s.lack.Short, func(d DeviceShortage) bool { return sameModel(d.DeviceModelID, s.target) }); i >= 0 {
			devices = append(devices, s.lack.Short[i])
		}
	}
	return best.slots, devices
}

// shortfall is the measurement of a request on one node and target model.
type shortfall struct {
	slots  Quantities
	lack   GPULack
	target *devicemodelentity.DeviceModelID
	// listed is false for a node with no GPU when a kernel asks for no model.
	listed bool
}

func (s shortfall) total() *big.Rat {
	total := new(big.Rat)
	for slot, q := range s.slots {
		if slot != ShortCudaDevices {
			total.Add(total, q)
		}
	}
	return total
}

func (s shortfall) compare(o shortfall) int {
	return cmp.Or(cmp.Compare(s.lack.Unmet, o.lack.Unmet), s.total().Cmp(o.total()), cmp.Compare(s.lack.Whole, o.lack.Whole))
}

func (n PlacementNode) shortfall(req PlacementRequest, target *devicemodelentity.DeviceModelID) shortfall {
	out := shortfall{slots: Quantities{}, target: target}
	gpu := req.asksGPU()
	for slot, want := range req.Demand {
		if gpu && slot == SlotCudaMem {
			continue
		}
		if short := new(big.Rat).Sub(want, n.free(slot)); short.Sign() > 0 {
			out.slots[slot] = short
		}
	}
	if !gpu {
		return out
	}
	if n.GPU != nil {
		out.lack = n.GPU.Lack(target, req.Kernels)
	} else {
		out.lack = lackOfNoGPU(req.Kernels)
	}
	mem := new(big.Rat).Sub(out.lack.Memory, n.free(SlotCudaMem))
	if mem.Cmp(out.lack.Over) < 0 {
		mem = out.lack.Over
	}
	if mem.Sign() > 0 {
		out.slots[SlotCudaMem] = mem
	}
	if out.lack.Whole > 0 {
		out.slots[ShortCudaDevices] = big.NewRat(int64(out.lack.Whole), 1)
	}
	return out
}

// lackOfNoGPU is the lack of a node with no device: all the kernels ask.
func lackOfNoGPU(kernels []FitKernel) GPULack {
	out := GPULack{Memory: new(big.Rat), Over: new(big.Rat)}
	for _, k := range kernels {
		if !k.asksGPU() {
			continue
		}
		devices := k.Devices
		if share := k.share(); share != nil {
			devices = 1
			out.Memory.Add(out.Memory, share)
			out.Over.Add(out.Over, share)
		}
		out.Whole += k.Devices
		out.Unmet++
		i := slices.IndexFunc(out.Short, func(d DeviceShortage) bool { return sameModel(d.DeviceModelID, k.DeviceModelID) })
		if i < 0 {
			i = len(out.Short)
			out.Short = append(out.Short, DeviceShortage{DeviceModelID: k.DeviceModelID})
		}
		out.Short[i].Devices += devices
	}
	return out
}

func sameModel(a, b *devicemodelentity.DeviceModelID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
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

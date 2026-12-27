package gpufit

import (
	"bytes"
	"cmp"
	"math/big"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
)

// Request is the GPU one kernel asks for: whole devices, or a memory share. A request with
// neither asks for no GPU.
type Request struct {
	// Model is nil when the request chooses no device model.
	Model *devicemodel.DeviceModelID
	// Devices is the number of whole devices, 0 for a memory share.
	Devices int32
	// Memory is the memory share in bytes, read when Devices is 0.
	Memory *big.Rat
}

func (r Request) asksGPU() bool {
	return r.Devices > 0 || (r.Memory != nil && r.Memory.Sign() > 0)
}

// Choice is the group chosen for one kernel. Memory, the memory of one device, is nil for a
// kernel that asks for no GPU.
type Choice struct {
	Model  *devicemodel.DeviceModelID
	Memory *big.Rat
}

// Placed is where the requests went.
type Placed struct {
	// Index is the position of the node in the list given to Pick.
	Index int
	// Choices are in the order of the requests.
	Choices []Choice
	// Left is the node with what the choices take, for the next kernels.
	Left Node
}

// Pick places all the requests on the first node that meets them.
func Pick(nodes []Node, reqs []Request) (Placed, bool) {
	for i, n := range nodes {
		if placed, ok := Place(n, reqs); ok {
			placed.Index = i
			return placed, true
		}
	}
	return Placed{}, false
}

// Place places all the requests on the node, one group per kernel, and leaves the node as it is.
// The kernel fewer groups can take goes first, then the larger request. It does not go back on a
// choice, so it can refuse some mixes of requests that another assignment would meet.
func Place(n Node, reqs []Request) (Placed, bool) {
	left := n
	left.Groups = slices.Clone(n.Groups)
	var order []int
	options := make([]int, len(reqs))
	for i, r := range reqs {
		if !r.asksGPU() {
			continue
		}
		order = append(order, i)
		for _, g := range n.Groups {
			if g.meets(r) {
				options[i]++
			}
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Or(cmp.Compare(options[a], options[b]), cmp.Compare(reqs[b].Devices, reqs[a].Devices), compareShare(reqs[b], reqs[a]))
	})
	choices := make([]Choice, len(reqs))
	for _, i := range order {
		best := -1
		for j, g := range left.Groups {
			if g.meets(reqs[i]) && (best < 0 || compareGroups(g, left.Groups[best]) < 0) {
				best = j
			}
		}
		if best < 0 {
			return Placed{}, false
		}
		choices[i] = Choice{Model: left.Groups[best].Model, Memory: left.Groups[best].Memory}
		left.Groups[best] = left.Groups[best].take(reqs[i])
	}
	return Placed{Choices: choices, Left: left}, true
}

// compareShare orders two memory shares; whole-device requests are equal here.
func compareShare(a, b Request) int {
	if a.Devices > 0 || b.Devices > 0 {
		return 0
	}
	return a.Memory.Cmp(b.Memory)
}

// meets reports whether the group alone covers the request.
func (g Group) meets(r Request) bool {
	if r.Model != nil && (g.Model == nil || *g.Model != *r.Model) {
		return false
	}
	if r.Devices > 0 {
		return g.Free() >= r.Devices
	}
	return g.Shareable > 0 && r.Memory.Cmp(g.Memory) <= 0 && r.Memory.Cmp(g.ShareableFree) <= 0
}

// take returns the group with what the request takes of it.
func (g Group) take(r Request) Group {
	if r.Devices > 0 {
		g.Whole += r.Devices
		spill := max(0, r.Devices-g.Exclusive)
		g.Exclusive = max(0, g.Exclusive-r.Devices)
		g.ShareableFree = less(g.ShareableFree, devicesMemory(spill, g.Memory))
		return g
	}
	g.Shared = new(big.Rat).Add(g.Shared, r.Memory)
	g.ShareableFree = less(g.ShareableFree, r.Memory)
	return g
}

// compareGroups orders the groups that meet a request: less memory, then a named model, then
// more free devices, then the id of the model.
func compareGroups(a, b Group) int {
	if c := a.Memory.Cmp(b.Memory); c != 0 {
		return c
	}
	if (a.Model == nil) != (b.Model == nil) {
		if a.Model != nil {
			return -1
		}
		return 1
	}
	if c := cmp.Compare(b.Free(), a.Free()); c != 0 || a.Model == nil {
		return c
	}
	l, r := a.Model.UUID(), b.Model.UUID()
	return bytes.Compare(l[:], r[:])
}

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
	// Memory is the cuda.mem the choices take.
	Memory *big.Rat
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
	return Placed{Choices: choices, Left: left, Memory: takenMemory(reqs, choices)}, true
}

// Within reports whether the free cuda.mem of the node covers what the choices take. It is not
// looked at when they take none.
func (p Placed) Within(free *big.Rat) bool {
	return p.Memory.Sign() == 0 || p.Memory.Cmp(free) <= 0
}

// takenMemory is the cuda.mem the requests take of the chosen groups.
func takenMemory(reqs []Request, choices []Choice) *big.Rat {
	out := new(big.Rat)
	for i, r := range reqs {
		switch {
		case r.Devices > 0:
			out.Add(out, devicesMemory(r.Devices, choices[i].Memory))
		case r.Memory != nil:
			out.Add(out, r.Memory)
		}
	}
	return out
}

// Lack is what a node lacks for the requests.
type Lack struct {
	// Memory is the cuda.mem the requests take: whole devices at the memory of a device of their
	// group, those the node does not have free too, and the memory shares.
	Memory *big.Rat
	// Over is the sum of what each memory share that no device holds is over the most one device
	// can give it.
	Over *big.Rat
	// Short are the devices short per model: the whole devices with none free, and one device for
	// each memory share no device holds.
	Short []Shortage
	// Whole is the number of whole devices among Short.
	Whole int32
	// Unmet is the number of requests with no group of their model on the node.
	Unmet int32
}

// Shortage is the number of devices of a model the requests are short of. A nil model is the
// devices with no model name.
type Shortage struct {
	Model   *devicemodel.DeviceModelID
	Devices int32
}

// Measure returns what the node lacks for the requests. They are placed on its groups as far as
// they go, those that choose a model first, then the larger ones. What a request of no model does
// not get from any group is counted on the target model.
func Measure(n Node, target *devicemodel.DeviceModelID, reqs []Request) Lack {
	var order []int
	for i, r := range reqs {
		if r.asksGPU() {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Or(cmp.Compare(anyModel(reqs[a]), anyModel(reqs[b])), cmp.Compare(reqs[b].Devices, reqs[a].Devices), compareShare(reqs[b], reqs[a]))
	})
	m := measure{lack: Lack{Memory: new(big.Rat), Over: new(big.Rat)}, groups: slices.Clone(n.Groups)}
	for _, i := range order {
		m.add(reqs[i], target)
	}
	return m.lack
}

func anyModel(r Request) int {
	if r.Model == nil {
		return 1
	}
	return 0
}

// measure is a Measure in progress: what is lacking and the groups with what is taken.
type measure struct {
	lack   Lack
	groups []Group
}

func (m *measure) add(r Request, target *devicemodel.DeviceModelID) {
	best := -1
	for j, g := range m.groups {
		if g.meets(r) && (best < 0 || compareGroups(g, m.groups[best]) < 0) {
			best = j
		}
	}
	if best >= 0 {
		if r.Devices > 0 {
			m.lack.Memory.Add(m.lack.Memory, devicesMemory(r.Devices, m.groups[best].Memory))
		} else {
			m.lack.Memory.Add(m.lack.Memory, r.Memory)
		}
		m.groups[best] = m.groups[best].take(r)
		return
	}
	model := r.Model
	if model == nil {
		model = target
	}
	// The group of the model that has the most to give.
	for j, g := range m.groups {
		if !sameModel(g.Model, model) {
			continue
		}
		if best < 0 || (r.Devices > 0 && g.Free() > m.groups[best].Free()) || (r.Devices == 0 && g.room().Cmp(m.groups[best].room()) > 0) {
			best = j
		}
	}
	if best < 0 {
		m.lack.Unmet++
	}
	if r.Devices == 0 {
		room := new(big.Rat)
		if best >= 0 {
			room = m.groups[best].room()
		}
		m.lack.Memory.Add(m.lack.Memory, r.Memory)
		m.lack.Over.Add(m.lack.Over, less(r.Memory, room))
		m.short(model, 1)
		return
	}
	var free int32
	if best >= 0 {
		m.lack.Memory.Add(m.lack.Memory, devicesMemory(r.Devices, m.groups[best].Memory))
		if free = m.groups[best].Free(); free > 0 {
			m.groups[best] = m.groups[best].take(Request{Devices: free})
		}
	}
	m.lack.Whole += r.Devices - free
	m.short(model, r.Devices-free)
}

func (m *measure) short(model *devicemodel.DeviceModelID, n int32) {
	for i, s := range m.lack.Short {
		if sameModel(s.Model, model) {
			m.lack.Short[i].Devices += n
			return
		}
	}
	m.lack.Short = append(m.lack.Short, Shortage{Model: model, Devices: n})
}

// room is the most one memory share can get of the group.
func (g Group) room() *big.Rat {
	if g.Shareable == 0 {
		return new(big.Rat)
	}
	if g.ShareableFree.Cmp(g.Memory) < 0 {
		return g.ShareableFree
	}
	return g.Memory
}

func sameModel(a, b *devicemodel.DeviceModelID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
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

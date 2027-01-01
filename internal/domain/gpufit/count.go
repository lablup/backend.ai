package gpufit

import (
	"math/big"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
)

// Device is a device of a node that is not gone.
type Device struct {
	ID uuid.UUID
	// Model is the id of the device model, the nil id for a device whose driver reports no name.
	Model uuid.UUID
	// Memory is in bytes.
	Memory    *big.Rat
	Shareable bool
}

// Hold is the GPU one kernel or replica holds on a node: it reserved or uses cuda.mem and did not
// free it.
type Hold struct {
	// Devices is the number of whole devices it holds, 0 for a memory share.
	Devices int32
	// Memory is the cuda.mem it holds.
	Memory *big.Rat
	// Model and DeviceMemory are the group the placement chose: the nil id and nil when none is
	// recorded.
	Model        uuid.UUID
	DeviceMemory *big.Rat
	// Received are the devices it got, gone ones included.
	Received []Received
}

// Received is one device a kernel or replica got. It is an alias, so a Hold converts from a
// struct of another package with the same fields.
type Received = struct {
	DeviceID uuid.UUID
	Memory   *big.Rat
}

// Group is the devices of a node that have one model and memory. The devices with no model name
// make one group per memory.
type Group struct {
	Model *devicemodel.DeviceModelID
	// Memory is the memory of one device.
	Memory *big.Rat
	Total  int32
	// Whole is the number of devices held as whole devices.
	Whole int32
	// Shared is the sum of the memory shares held.
	Shared *big.Rat
	// Shareable is the number of devices that several claims can share.
	Shareable int32
	// ShareableFree is the memory left on the shareable devices.
	ShareableFree *big.Rat
	// Exclusive is the number of devices that cannot be shared and that nothing holds.
	Exclusive int32
	// Unrecorded is that of the node: no device of the group is free then.
	Unrecorded bool
}

// Free is the number of devices nothing holds: the total less the whole devices and the
// devices the shares take at least. It is 0 on an unrecorded node, where nothing can be placed.
func (g Group) Free() int32 {
	if g.Unrecorded || g.Memory.Sign() <= 0 {
		return 0
	}
	q := new(big.Rat).Quo(g.Shared, g.Memory)
	taken, rest := new(big.Int).QuoRem(q.Num(), q.Denom(), new(big.Int))
	if rest.Sign() > 0 {
		taken.Add(taken, big.NewInt(1))
	}
	free := big.NewInt(int64(g.Total) - int64(g.Whole))
	if free.Sub(free, taken).Sign() <= 0 {
		return 0
	}
	return int32(free.Int64())
}

// Node is the GPU groups of one agent.
type Node struct {
	ID     entity.AgentID
	Groups []Group
	// Unrecorded is true when a kernel or replica holds a GPU of the agent with no group and no
	// device recorded. Which devices are left is unknown then, so no group has a free device or
	// shareable memory and no GPU is placed on the agent (BEP-1105).
	Unrecorded bool
}

// ModelID returns the model of a device or a kernel as read from the database, nil for the nil id.
func ModelID(v uuid.UUID) *devicemodel.DeviceModelID {
	if v == uuid.Nil {
		return nil
	}
	id := entity.NewID[devicemodel.Kind](v)
	return &id
}

type groupKey struct {
	model  devicemodel.DeviceModelID
	named  bool
	memory string
}

func keyOf(model *devicemodel.DeviceModelID, memory *big.Rat) groupKey {
	k := groupKey{memory: memory.RatString()}
	if model != nil {
		k.model, k.named = *model, true
	}
	return k
}

// tally is what the holds take of one group, by the kind of the hold.
type tally struct {
	wholeShareable, wholeExclusive int32
	// unreceived is the whole devices of kernels whose devices are not recorded yet.
	unreceived int32
}

// NewNode counts the groups of an agent from its devices that are not gone and the holds on it.
// A hold with recorded devices counts those that are not gone, each in its own group; one
// without counts in the group the placement chose.
func NewNode(id entity.AgentID, devices []Device, holds []Hold) Node {
	n := Node{ID: id}
	at := map[groupKey]int{}
	byID := make(map[uuid.UUID]Device, len(devices))
	for _, d := range devices {
		byID[d.ID] = d
		model := ModelID(d.Model)
		k := keyOf(model, d.Memory)
		i, ok := at[k]
		if !ok {
			i = len(n.Groups)
			at[k] = i
			n.Groups = append(n.Groups, Group{Model: model, Memory: d.Memory, Shared: new(big.Rat)})
		}
		n.Groups[i].Total++
		if d.Shareable {
			n.Groups[i].Shareable++
		}
	}
	tallies := make([]tally, len(n.Groups))
	for _, h := range holds {
		switch {
		case len(h.Received) > 0:
			for _, r := range h.Received {
				d, ok := byID[r.DeviceID]
				if !ok {
					continue
				}
				i := at[keyOf(ModelID(d.Model), d.Memory)]
				switch {
				case h.Devices == 0:
					n.Groups[i].Shared.Add(n.Groups[i].Shared, r.Memory)
				case d.Shareable:
					tallies[i].wholeShareable++
				default:
					tallies[i].wholeExclusive++
				}
			}
		case h.DeviceMemory == nil:
			n.Unrecorded = true
		default:
			i, ok := at[keyOf(ModelID(h.Model), h.DeviceMemory)]
			switch {
			case !ok:
			case h.Devices == 0:
				n.Groups[i].Shared.Add(n.Groups[i].Shared, h.Memory)
			default:
				tallies[i].unreceived += h.Devices
			}
		}
	}
	for i := range n.Groups {
		g, t := &n.Groups[i], tallies[i]
		g.Whole = t.wholeShareable + t.wholeExclusive + t.unreceived
		// A whole device whose device is unknown takes a device that cannot be shared first.
		open := max(0, g.Total-g.Shareable-t.wholeExclusive)
		g.Exclusive = max(0, open-t.unreceived)
		spill := t.wholeShareable + max(0, t.unreceived-open)
		g.ShareableFree = less(new(big.Rat).Sub(devicesMemory(g.Shareable, g.Memory), g.Shared), devicesMemory(spill, g.Memory))
		if n.Unrecorded {
			g.Unrecorded, g.ShareableFree = true, new(big.Rat)
		}
	}
	return n
}

func devicesMemory(n int32, memory *big.Rat) *big.Rat {
	return new(big.Rat).Mul(big.NewRat(int64(n), 1), memory)
}

// less returns a less b, not below 0.
func less(a, b *big.Rat) *big.Rat {
	out := new(big.Rat).Sub(a, b)
	if out.Sign() < 0 {
		return new(big.Rat)
	}
	return out
}

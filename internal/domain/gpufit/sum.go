package gpufit

import (
	"bytes"
	"cmp"
	"math/big"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
)

// Count is the devices of one model and memory over several nodes. The devices with no model
// name make one count per memory.
type Count struct {
	Model *devicemodel.DeviceModelID
	// Memory is the memory of one device.
	Memory *big.Rat
	Total  int32
	// Free is the sum of Group.Free of the nodes: the devices that can be placed on now.
	Free int32
}

// Sum adds up the groups of the nodes per model and memory. The counts are in the order of the
// memory, then a named model first, then the id of the model.
func Sum(nodes []Node) []Count {
	var out []Count
	at := map[groupKey]int{}
	for _, n := range nodes {
		for _, g := range n.Groups {
			k := keyOf(g.Model, g.Memory)
			i, ok := at[k]
			if !ok {
				i = len(out)
				at[k] = i
				out = append(out, Count{Model: g.Model, Memory: g.Memory})
			}
			out[i].Total += g.Total
			out[i].Free += g.Free()
		}
	}
	slices.SortFunc(out, compareCounts)
	return out
}

func compareCounts(a, b Count) int {
	if c := a.Memory.Cmp(b.Memory); c != 0 {
		return c
	}
	if a.Model == nil || b.Model == nil {
		return cmp.Compare(unnamed(a), unnamed(b))
	}
	l, r := a.Model.UUID(), b.Model.UUID()
	return bytes.Compare(l[:], r[:])
}

func unnamed(c Count) int {
	if c.Model == nil {
		return 1
	}
	return 0
}

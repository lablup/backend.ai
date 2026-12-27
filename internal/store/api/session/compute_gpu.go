package sessionstore

import (
	"math/big"

	"github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/gpufit"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/devicecount"
)

// nodeGPU is the GPU of one agent of a schedule computation, placed on with the rule of the
// placement of the worker (domain/gpufit).
type nodeGPU struct{ node gpufit.Node }

func newNodeGPU(a devicecount.Agent) nodeGPU {
	devices := make([]gpufit.Device, len(a.Devices))
	for i, d := range a.Devices {
		devices[i] = gpufit.Device(d)
	}
	holds := make([]gpufit.Hold, len(a.Holds))
	for i, h := range a.Holds {
		holds[i] = gpufit.Hold(h)
	}
	return nodeGPU{node: gpufit.NewNode(a.ID, devices, holds)}
}

func gpuRequests(kernels []session.FitKernel) []gpufit.Request {
	out := make([]gpufit.Request, len(kernels))
	for i, k := range kernels {
		out[i] = gpufit.Request{Model: k.DeviceModelID, Devices: k.Devices, Memory: new(big.Rat)}
		if mem := k.Demand[session.SlotCudaMem]; k.Devices == 0 && mem != nil {
			out[i].Memory = mem
		}
	}
	return out
}

func (g nodeGPU) Place(kernels []session.FitKernel, freeMemory *big.Rat) (session.GPUPlaced, bool) {
	placed, ok := gpufit.Place(g.node, gpuRequests(kernels))
	if !ok || !placed.Within(freeMemory) {
		return session.GPUPlaced{}, false
	}
	models := make([]*devicemodel.DeviceModelID, len(placed.Choices))
	for i, c := range placed.Choices {
		models[i] = c.Model
	}
	return session.GPUPlaced{Models: models, Memory: placed.Memory, Left: nodeGPU{node: placed.Left}}, true
}

// Devices describes one group of the node: of those the kernels may take, the one with the most
// free devices for whole devices, or the most shareable memory left for shares.
func (g nodeGPU) Devices(kernels []session.FitKernel) *session.PlacementDevices {
	reqs := gpuRequests(kernels)
	whole := false
	for _, r := range reqs {
		whole = whole || r.Devices > 0
	}
	var best *gpufit.Group
	for _, group := range g.node.Groups {
		if !mayTake(reqs, group) {
			continue
		}
		if best == nil || whole && group.Free() > best.Free() || !whole && group.ShareableFree.Cmp(best.ShareableFree) > 0 {
			best = &group
		}
	}
	if best == nil {
		return nil
	}
	return &session.PlacementDevices{Memory: best.Memory, Shareable: best.Shareable, Free: best.Free()}
}

// mayTake reports whether a request of a GPU may take devices of the group.
func mayTake(reqs []gpufit.Request, group gpufit.Group) bool {
	for _, r := range reqs {
		if (r.Devices > 0 || r.Memory.Sign() > 0) && (r.Model == nil || group.Model != nil && *group.Model == *r.Model) {
			return true
		}
	}
	return false
}

func (g nodeGPU) Models() []*devicemodel.DeviceModelID {
	out := make([]*devicemodel.DeviceModelID, len(g.node.Groups))
	for i, group := range g.node.Groups {
		out[i] = group.Model
	}
	return out
}

func (g nodeGPU) Short(model *devicemodel.DeviceModelID, kernels []session.FitKernel) int32 {
	return gpufit.Short(g.node, model, gpuRequests(kernels))
}

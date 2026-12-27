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

func (g nodeGPU) Lack(target *devicemodel.DeviceModelID, kernels []session.FitKernel) session.GPULack {
	lack := gpufit.Measure(g.node, target, gpuRequests(kernels))
	short := make([]session.DeviceShortage, len(lack.Short))
	for i, s := range lack.Short {
		short[i] = session.DeviceShortage{DeviceModelID: s.Model, Devices: s.Devices}
	}
	return session.GPULack{Memory: lack.Memory, Over: lack.Over, Short: short, Whole: lack.Whole, Unmet: lack.Unmet}
}

func (g nodeGPU) Models() []*devicemodel.DeviceModelID {
	var out []*devicemodel.DeviceModelID
	seen := map[devicemodel.DeviceModelID]bool{}
	unnamed := false
	for _, group := range g.node.Groups {
		switch {
		case group.Model == nil && !unnamed:
			unnamed = true
			out = append(out, nil)
		case group.Model != nil && !seen[*group.Model]:
			seen[*group.Model] = true
			out = append(out, group.Model)
		}
	}
	return out
}

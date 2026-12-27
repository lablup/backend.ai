package session_test

import (
	"math/big"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func qty(kv ...any) session.Quantities {
	out := session.Quantities{}
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = new(big.Rat).SetInt64(int64(kv[i+1].(int)))
	}
	return out
}

func node(last byte, arch string, designated bool, free session.Quantities) session.PlacementNode {
	id := uuid.UUID{15: last}
	return session.PlacementNode{ID: id, Architecture: arch, Designated: designated, Free: free}
}

func TestPlacementPicksTheDesignatedThenTheLowestID(t *testing.T) {
	p := session.Placement{Nodes: []session.PlacementNode{
		node(3, "x86_64", true, qty("cpu", 4)), node(1, "x86_64", false, qty("cpu", 4)), node(2, "x86_64", true, qty("cpu", 4)),
	}}
	got, ok := p.Pick(session.PlacementRequest{Demand: qty("cpu", 2), Architectures: []string{"x86_64"}})
	if !ok || got.ID[15] != 2 {
		t.Fatalf("picked %v, %v; want the designated node with the lowest id", got.ID, ok)
	}
	got, ok = p.Pick(session.PlacementRequest{Demand: qty("cpu", 2), Architectures: []string{"x86_64"}, OnlyDesignated: true})
	if !ok || !got.Designated {
		t.Fatalf("a strict request picked %v", got.ID)
	}
}

func TestPlacementLeavesOutOtherArchitecturesAndFullNodes(t *testing.T) {
	p := session.Placement{Nodes: []session.PlacementNode{
		node(1, "aarch64", false, qty("cpu", 8)), node(2, "x86_64", false, qty("cpu", 1)),
	}}
	if _, ok := p.Pick(session.PlacementRequest{Demand: qty("cpu", 2), Architectures: []string{"x86_64"}}); ok {
		t.Error("no node fits: one is of another architecture and the other is short")
	}
	if got, _ := p.Shortfall(session.PlacementRequest{Demand: qty("cpu", 2), Architectures: []string{"x86_64"}}); got["cpu"].Cmp(big.NewRat(1, 1)) != 0 {
		t.Errorf("shortfall = %v, want 1 cpu", got)
	}
}

func TestAZeroDemandOfASlotTheNodeLacksFits(t *testing.T) {
	p := session.Placement{Nodes: []session.PlacementNode{node(1, "x86_64", false, qty("cpu", 4))}}
	if _, ok := p.Pick(session.PlacementRequest{Demand: qty("cpu", 1, "cuda", 0), Architectures: []string{"x86_64"}}); !ok {
		t.Error("a demand of 0 does not need the slot")
	}
	if _, ok := p.Pick(session.PlacementRequest{Demand: qty("cuda", 1), Architectures: []string{"x86_64"}}); ok {
		t.Error("a slot the node lacks has no free quantity")
	}
}

func fitKernels(archs ...string) []session.FitKernel {
	out := make([]session.FitKernel, len(archs))
	for i, a := range archs {
		out[i] = session.FitKernel{Demand: qty("cpu", 3), Architecture: a}
	}
	return out
}

func TestFitSingleNodeNeedsOneNodeForAllKernels(t *testing.T) {
	p := session.Placement{Nodes: []session.PlacementNode{node(1, "x86_64", false, qty("cpu", 4)), node(2, "x86_64", false, qty("cpu", 4))}}
	got, err := session.Fit(p, session.SingleNode, false, fitKernels("x86_64", "x86_64"))
	if err != nil || got[0].Success || got[1].Success {
		t.Fatalf("outcome = %+v, %v; the two kernels together need 6 and no node has it", got, err)
	}
	if got[0].Shortfall["cpu"].Cmp(big.NewRat(2, 1)) != 0 {
		t.Errorf("shortfall = %v, want 2", got[0].Shortfall)
	}
}

func TestFitMultiNodeCountsThePlacedKernelsAndKeepsAFailedOneOut(t *testing.T) {
	p := session.Placement{Nodes: []session.PlacementNode{node(1, "x86_64", false, qty("cpu", 4)), node(2, "x86_64", false, qty("cpu", 4))}}
	got, err := session.Fit(p, session.MultiNode, false, fitKernels("x86_64", "x86_64", "x86_64"))
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].Success || !got[1].Success || got[2].Success {
		t.Fatalf("outcome = %+v, want the first two placed and the third short", got)
	}
}

func TestFitWithNoEligibleNodeIsAConflict(t *testing.T) {
	p := session.Placement{Nodes: []session.PlacementNode{node(1, "aarch64", false, qty("cpu", 4))}}
	if _, err := session.Fit(p, session.MultiNode, false, fitKernels("x86_64")); err == nil {
		t.Error("no node of the architecture is a conflict")
	}
	if _, err := session.Fit(session.Placement{}, session.SingleNode, false, fitKernels("x86_64")); err == nil {
		t.Error("no node at all is a conflict")
	}
}

func TestComputeInputValidate(t *testing.T) {
	in := session.ComputeInput{ClusterMode: session.SingleNode, Kernels: make([]session.ComputeKernel, 1)}
	if err := in.Validate(); err != nil {
		t.Errorf("valid input: %v", err)
	}
	in.Kernels = nil
	wantInvalid(t, in.Validate())
	in = session.ComputeInput{ClusterMode: "x", Kernels: make([]session.ComputeKernel, 1)}
	wantInvalid(t, in.Validate())
}

// fakeGPU stands for the GPU of a node: it places the whole devices it has free when the free
// cuda.mem covers their memory. The rules of the devices are those of domain/gpufit.
type fakeGPU struct {
	free   int32
	memory int64
}

func (g fakeGPU) Place(kernels []session.FitKernel, freeMemory *big.Rat) (session.GPUPlaced, bool) {
	var devices int32
	for _, k := range kernels {
		devices += k.Devices
	}
	takes := big.NewRat(int64(devices)*g.memory, 1)
	if devices > g.free || takes.Cmp(freeMemory) > 0 {
		return session.GPUPlaced{}, false
	}
	return session.GPUPlaced{Models: make([]*devicemodel.DeviceModelID, len(kernels)), Memory: takes, Left: fakeGPU{free: g.free - devices, memory: g.memory}}, true
}

func (g fakeGPU) Lack(_ *devicemodel.DeviceModelID, kernels []session.FitKernel) session.GPULack {
	out := session.GPULack{Memory: new(big.Rat), Over: new(big.Rat)}
	var devices int32
	for _, k := range kernels {
		devices += k.Devices
		if mem := k.Demand[session.SlotCudaMem]; k.Devices == 0 && mem != nil && mem.Cmp(big.NewRat(g.memory, 1)) > 0 {
			out.Over.Sub(mem, big.NewRat(g.memory, 1))
			out.Memory.Add(out.Memory, mem)
		}
	}
	out.Memory.Add(out.Memory, big.NewRat(int64(devices)*g.memory, 1))
	if short := devices - g.free; short > 0 {
		out.Whole, out.Short = short, []session.DeviceShortage{{Devices: short}}
	}
	return out
}

func (fakeGPU) Models() []*devicemodel.DeviceModelID { return []*devicemodel.DeviceModelID{nil} }

// gpuNode is a node with freeDevices devices of the given memory.
func gpuNode(last byte, free session.Quantities, freeDevices int32, memory int64) session.PlacementNode {
	n := node(last, "x86_64", false, free)
	n.GPU = fakeGPU{free: freeDevices, memory: memory}
	return n
}

func deviceKernels(n ...int32) []session.FitKernel {
	out := make([]session.FitKernel, len(n))
	for i, d := range n {
		out[i] = session.FitKernel{Demand: qty("cuda.mem", 0), Architecture: "x86_64", Devices: d}
	}
	return out
}

func devicesRequest(n int32) session.PlacementRequest {
	return session.PlacementRequest{Kernels: deviceKernels(n), Demand: qty("cuda.mem", 0), Architectures: []string{"x86_64"}}
}

func TestAMemoryShareIsShortByTheExcessOverOneDevice(t *testing.T) {
	// The node has 2 devices of 40 and a free memory of 80 in sum, which is no room for a share of 50.
	n := gpuNode(1, qty("cuda.mem", 80), 2, 40)
	req := session.PlacementRequest{
		Kernels: []session.FitKernel{{Demand: qty("cuda.mem", 50), Architecture: "x86_64"}},
		Demand:  qty("cuda.mem", 50), Architectures: []string{"x86_64"},
	}
	if got, _ := (session.Placement{Nodes: []session.PlacementNode{n}}).Shortfall(req); got["cuda.mem"].Cmp(big.NewRat(10, 1)) != 0 {
		t.Errorf("shortfall = %v, want 10 of cuda.mem, the excess over one device", got)
	}
}

func TestAGPURequestIsPlacedByTheGPUOfTheNode(t *testing.T) {
	p := session.Placement{Nodes: []session.PlacementNode{
		node(1, "x86_64", false, qty("cpu", 8)),
		gpuNode(2, qty("cuda.mem", 80), 1, 40),
		gpuNode(3, qty("cuda.mem", 160), 2, 40),
	}}
	got, ok := p.Pick(devicesRequest(2))
	if !ok || got.ID[15] != 3 {
		t.Fatalf("picked %v, %v; want the node with 2 free devices", got.ID, ok)
	}
	if _, ok := p.Pick(devicesRequest(3)); ok {
		t.Error("3 devices fit nodes that have 0, 1 and 2 free")
	}
	// The node without a GPU is not the closest one.
	slots, devices := p.Shortfall(devicesRequest(3))
	if slots[session.ShortCudaDevices].Cmp(big.NewRat(1, 1)) != 0 {
		t.Errorf("shortfall = %v, want 1 device from the closest node", slots)
	}
	if len(devices) != 1 || devices[0].DeviceModelID != nil || devices[0].Devices != 1 {
		t.Errorf("device shortage = %+v, want 1 device of no model", devices)
	}
}

func TestFitMultiNodeTakesTheDevicesOfTheNode(t *testing.T) {
	p := session.Placement{Nodes: []session.PlacementNode{gpuNode(1, qty("cuda.mem", 80), 2, 40)}}
	got, err := session.Fit(p, session.MultiNode, false, deviceKernels(1, 1, 1))
	if err != nil || !got[0].Success || !got[1].Success || got[2].Success {
		t.Fatalf("multi node = %+v, %v, want the first two kernels to take the 2 devices one after another", got, err)
	}
	if len(got[2].DeviceShort) != 1 || got[2].DeviceShort[0].Devices != 1 {
		t.Errorf("device shortage = %+v, want 1", got[2].DeviceShort)
	}
}

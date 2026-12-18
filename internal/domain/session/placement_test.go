package session_test

import (
	"math/big"
	"testing"

	"github.com/google/uuid"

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
	if got := p.Shortfall(session.PlacementRequest{Demand: qty("cpu", 2), Architectures: []string{"x86_64"}}); got["cpu"].Cmp(big.NewRat(1, 1)) != 0 {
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

// gpuNode is a node whose GPU has devices of the given memory, of which freeDevices are not held.
func gpuNode(last byte, free session.Quantities, freeDevices int32, memory int64) session.PlacementNode {
	n := node(last, "x86_64", false, free)
	n.Devices = &session.PlacementDevices{Memory: big.NewRat(memory, 1), Shareable: 8, Free: freeDevices}
	return n
}

func TestAMemoryShareIsAtMostTheMemoryOfOneDevice(t *testing.T) {
	// The node has 2 devices of 40 and a free memory of 80 in sum, which is no room for a share of 50.
	p := session.Placement{Nodes: []session.PlacementNode{gpuNode(1, qty("cuda.mem", 80), 2, 40)}}
	arch := []string{"x86_64"}
	if _, ok := p.Pick(session.PlacementRequest{Demand: qty("cuda.mem", 40), Share: big.NewRat(40, 1), Architectures: arch}); !ok {
		t.Error("a share of one whole device's memory was refused")
	}
	req := session.PlacementRequest{Demand: qty("cuda.mem", 50), Share: big.NewRat(50, 1), Architectures: arch}
	if _, ok := p.Pick(req); ok {
		t.Error("a share over the memory of one device was accepted")
	}
	if got := p.Shortfall(req); got["cuda.mem"].Cmp(big.NewRat(10, 1)) != 0 {
		t.Errorf("shortfall = %v, want 10 of cuda.mem, the excess over one device", got)
	}
}

func TestWholeDevicesNeedFreeDevicesAndTakeTheirMemory(t *testing.T) {
	arch := []string{"x86_64"}
	p := session.Placement{Nodes: []session.PlacementNode{
		node(1, "x86_64", false, qty("cpu", 8)),
		gpuNode(2, qty("cpu", 8, "cuda.mem", 80), 1, 40),
		gpuNode(3, qty("cpu", 8, "cuda.mem", 160), 2, 40),
	}}
	req := session.PlacementRequest{Demand: qty("cpu", 1, "cuda.mem", 0), Devices: 2, Architectures: arch}
	got, ok := p.Pick(req)
	if !ok || got.ID[15] != 3 {
		t.Fatalf("picked %v, %v; want the node with 2 free devices", got.ID, ok)
	}
	req.Devices = 3
	if _, ok := p.Pick(req); ok {
		t.Error("3 devices fit nodes that have 0, 1 and 2 free")
	}
	if got := p.Shortfall(req); got[session.ShortCudaDevices].Cmp(big.NewRat(1, 1)) != 0 {
		t.Errorf("shortfall = %v, want 1 device from the closest node", got)
	}
}

func TestWholeDevicesAreShortOfMemoryWhenTheSlotHasNoRoom(t *testing.T) {
	// The devices are free by count, but memory shares hold the memory of the slot.
	p := session.Placement{Nodes: []session.PlacementNode{gpuNode(1, qty("cuda.mem", 40), 2, 40)}}
	req := session.PlacementRequest{Demand: qty("cuda.mem", 0), Devices: 2, Architectures: []string{"x86_64"}}
	if _, ok := p.Pick(req); ok {
		t.Fatal("2 devices of 40 fit a free memory of 40")
	}
	if got := p.Shortfall(req); got["cuda.mem"].Cmp(big.NewRat(40, 1)) != 0 {
		t.Errorf("shortfall = %v, want 40 of cuda.mem", got)
	}
}

func TestFitOfWholeDevicesTakesTheDevicesOfTheNode(t *testing.T) {
	p := session.Placement{Nodes: []session.PlacementNode{gpuNode(1, qty("cuda.mem", 80), 2, 40)}}
	kernels := []session.FitKernel{
		{Demand: qty("cuda.mem", 0), Architecture: "x86_64", Devices: 1},
		{Demand: qty("cuda.mem", 0), Architecture: "x86_64", Devices: 1},
		{Demand: qty("cuda.mem", 0), Architecture: "x86_64", Devices: 1},
	}
	single, err := session.Fit(p, session.SingleNode, false, kernels[:2])
	if err != nil || !single[0].Success || !single[1].Success {
		t.Fatalf("single node of 2 kernels of 1 device = %+v, %v, want both to fit 2 devices", single, err)
	}
	single, err = session.Fit(p, session.SingleNode, false, kernels)
	if err != nil || single[0].Success {
		t.Fatalf("single node of 3 kernels = %+v, %v, want none to fit 2 devices", single, err)
	}
	multi, err := session.Fit(p, session.MultiNode, false, kernels)
	if err != nil || !multi[0].Success || !multi[1].Success || multi[2].Success {
		t.Fatalf("multi node = %+v, %v, want the first two kernels to take the 2 devices one after another", multi, err)
	}
}

func TestAShareKernelAndADeviceKernelOfOneSession(t *testing.T) {
	p := session.Placement{Nodes: []session.PlacementNode{gpuNode(1, qty("cuda.mem", 80), 2, 40)}}
	kernels := []session.FitKernel{
		{Demand: qty("cuda.mem", 0), Architecture: "x86_64", Devices: 1},
		{Demand: qty("cuda.mem", 30), Architecture: "x86_64"},
	}
	out, err := session.Fit(p, session.SingleNode, false, kernels)
	if err != nil || !out[0].Success {
		t.Fatalf("Fit = %+v, %v, want the 40 of the device and the share of 30 to fit 80", out, err)
	}
	kernels[1].Demand = qty("cuda.mem", 45)
	out, err = session.Fit(p, session.SingleNode, false, kernels)
	if err != nil || out[0].Success {
		t.Fatalf("Fit = %+v, %v, want a share of 45 over one device of 40 to fail the session", out, err)
	}
}

func TestAMemoryShareIsNotPlacedOnANodeWithoutAShareableDevice(t *testing.T) {
	arch := []string{"x86_64"}
	plain := gpuNode(1, qty("cuda.mem", 80), 2, 40)
	plain.Devices.Shareable = 0
	shared := gpuNode(2, qty("cuda.mem", 80), 2, 40)
	p := session.Placement{Nodes: []session.PlacementNode{plain, shared}}
	share := session.PlacementRequest{Demand: qty("cuda.mem", 10), Share: big.NewRat(10, 1), Architectures: arch}
	got, ok := p.Pick(share)
	if !ok || got.ID != shared.ID {
		t.Errorf("a share was placed on %v, want the node with a shareable device", got.ID)
	}
	if _, ok := (session.Placement{Nodes: []session.PlacementNode{plain}}).Pick(share); ok {
		t.Error("a share was placed on a node without a shareable device")
	}
	if short := plain.Shortfall(share); short[session.SlotCudaMem] == nil || short[session.SlotCudaMem].Cmp(big.NewRat(10, 1)) != 0 {
		t.Errorf("shortfall = %v, want the whole share as the shortfall of cuda.mem", short)
	}
	whole := session.PlacementRequest{Demand: qty("cuda.mem", 0), Devices: 1, Architectures: arch}
	if _, ok := (session.Placement{Nodes: []session.PlacementNode{plain}}).Pick(whole); !ok {
		t.Error("a whole device was refused on a node without a shareable device")
	}
}

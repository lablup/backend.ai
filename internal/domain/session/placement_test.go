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

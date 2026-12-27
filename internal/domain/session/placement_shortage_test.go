package session_test

import (
	"math/big"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func TestFitCountsOnlyTheKernelsOfAModelOnNodesWithNoDevice(t *testing.T) {
	h100 := entity.NewID[devicemodelentity.Kind](uuid.UUID{1})
	a100 := entity.NewID[devicemodelentity.Kind](uuid.UUID{2})
	kernels := deviceKernels(2, 1)
	kernels[0].DeviceModelID, kernels[1].DeviceModelID = &h100, &a100
	p := session.Placement{Nodes: []session.PlacementNode{node(1, "x86_64", false, session.Quantities{})}}
	fits, err := session.Fit(p, session.SingleNode, false, kernels)
	if err != nil {
		t.Fatal(err)
	}
	got := fits[0].DeviceShort
	if len(got) != 2 || *got[0].DeviceModelID != h100 || got[0].Devices != 2 || *got[1].DeviceModelID != a100 || got[1].Devices != 1 {
		t.Errorf("device shortage = %+v, want 2 of the H100 and 1 of the A100", got)
	}
}

func TestFitListsNoModelForAKernelOfNoneOnNodesWithNoDevice(t *testing.T) {
	h100 := entity.NewID[devicemodelentity.Kind](uuid.UUID{1})
	kernels := deviceKernels(2, 1)
	kernels[0].DeviceModelID = &h100
	p := session.Placement{Nodes: []session.PlacementNode{node(1, "x86_64", false, session.Quantities{})}}
	fits, err := session.Fit(p, session.SingleNode, false, kernels)
	if err != nil {
		t.Fatal(err)
	}
	if got := fits[0].DeviceShort; len(got) != 1 || *got[0].DeviceModelID != h100 || got[0].Devices != 2 {
		t.Errorf("device shortage = %+v, want 2 of the H100 alone", got)
	}
}

// cannedGPU takes no kernel and lacks what it is told to for each target model.
type cannedGPU struct {
	models []*devicemodelentity.DeviceModelID
	lacks  map[devicemodelentity.DeviceModelID]session.GPULack
}

func (cannedGPU) Place([]session.FitKernel, *big.Rat) (session.GPUPlaced, bool) {
	return session.GPUPlaced{}, false
}

func (g cannedGPU) Models() []*devicemodelentity.DeviceModelID { return g.models }

func (g cannedGPU) Lack(target *devicemodelentity.DeviceModelID, _ []session.FitKernel) session.GPULack {
	return g.lacks[*target]
}

func TestFitLeavesOutAModelItsBestNodeIsNotShortOf(t *testing.T) {
	h100 := entity.NewID[devicemodelentity.Kind](uuid.UUID{1})
	a100 := entity.NewID[devicemodelentity.Kind](uuid.UUID{2})
	lack := func(unmet int32, mem int64, short ...session.DeviceShortage) session.GPULack {
		return session.GPULack{Memory: big.NewRat(mem, 1), Over: new(big.Rat), Short: short, Unmet: unmet}
	}
	at := func(id byte, m *devicemodelentity.DeviceModelID, l session.GPULack) session.PlacementNode {
		n := node(id, "x86_64", false, session.Quantities{})
		n.GPU = cannedGPU{models: []*devicemodelentity.DeviceModelID{m}, lacks: map[devicemodelentity.DeviceModelID]session.GPULack{*m: l}}
		return n
	}
	p := session.Placement{Nodes: []session.PlacementNode{
		at(1, &h100, lack(0, 0, session.DeviceShortage{DeviceModelID: &h100, Devices: 1})),
		at(2, &a100, lack(1, 0, session.DeviceShortage{DeviceModelID: &h100, Devices: 2})),
		at(3, &a100, lack(1, 40, session.DeviceShortage{DeviceModelID: &a100, Devices: 1})),
	}}
	kernels := deviceKernels(2, 1)
	kernels[0].DeviceModelID = &h100
	fits, err := session.Fit(p, session.SingleNode, false, kernels)
	if err != nil {
		t.Fatal(err)
	}
	if got := fits[0].DeviceShort; len(got) != 1 || *got[0].DeviceModelID != h100 {
		t.Errorf("device shortage = %+v, want the H100 alone", got)
	}
}

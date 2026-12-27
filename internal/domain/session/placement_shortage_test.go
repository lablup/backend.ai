package session_test

import (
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

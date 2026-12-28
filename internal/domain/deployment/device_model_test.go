package deployment_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func deviceModelID() devicemodelentity.DeviceModelID {
	return entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
}

func TestCheckDeviceModelRequest(t *testing.T) {
	model := deviceModelID()
	slot := func(name, quantity string) []deployment.SlotQuantity {
		return []deployment.SlotQuantity{{SlotName: name, Quantity: quantity}}
	}
	for name, tc := range map[string]struct {
		model   *devicemodelentity.DeviceModelID
		slots   []deployment.SlotQuantity
		devices int32
		refused bool
	}{
		"no model":    {nil, slot("cpu", "1"), 0, false},
		"cuda.device": {&model, slot("cuda.device", "1"), 0, false},
		"cuda.shares": {&model, slot("cuda.shares", "0.5"), 0, false},
		"cuda.mem":    {&model, slot("cuda.mem", "1073741824"), 0, false},
		"no GPU slot": {&model, slot("cpu", "1"), 0, true},
		"zero GPU":    {&model, slot("cuda.device", "0"), 0, true},
		"no slots":    {&model, nil, 0, true},
		"devices":     {&model, slot("cuda.mem", "0"), 1, false},
	} {
		err := deployment.CheckDeviceModelRequest(errcode.Create, tc.model, deployment.GPURequest{Slots: tc.slots, Devices: tc.devices})
		if errors.Is(err, errcode.InvalidInput) != tc.refused || (err != nil) != tc.refused {
			t.Errorf("%s: %v, want refused = %v", name, err, tc.refused)
		}
	}
}

func TestReplaceDeviceModel(t *testing.T) {
	from, to, other := deviceModelID(), deviceModelID(), deviceModelID()
	revision := from
	spec := deployment.DeploymentGroupSpec{
		Revision:      deployment.DeploymentGroupRevisionSpec{DeviceModelID: &revision},
		ModelRevision: &deployment.DeploymentGroupRevisionSpec{DeviceModelID: &other},
	}
	spec.ReplaceDeviceModel(from, to)
	if *spec.Revision.DeviceModelID != to || *spec.ModelRevision.DeviceModelID != other {
		t.Errorf("models = %v, %v, want %v, %v", spec.Revision.DeviceModelID, spec.ModelRevision.DeviceModelID, to, other)
	}
}

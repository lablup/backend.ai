package sessionstore_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// A device model is refused as a create refuses it.
func TestComputeScheduleRefusesADeviceModelAsACreateDoes(t *testing.T) {
	e := newEnv(t)
	e.ProvisionUser(t)
	model := e.ModelAgent(t, "H100", 2, 80)
	unknown := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	for name, tc := range map[string]struct {
		model *devicemodelentity.DeviceModelID
		gpu   []session.SlotInput
	}{
		"no GPU request": {&model, nil},
		"unknown model":  {&unknown, []session.SlotInput{slot("cuda.device", "1")}},
	} {
		in := e.computeGPU(session.SingleNode, tc.gpu)
		in.Kernels[0].DeviceModelID = tc.model
		_, computed := e.store.ComputeSchedule(e.admin, in)
		k := in.Kernels[0]
		_, created := e.store.Create(e.admin, session.CreateInput{
			ProjectID: in.ProjectID, ResourceGroupID: &in.ResourceGroupID,
			KernelGroup: session.KernelGroupInput{ImageID: k.ImageID, Resources: k.Resources, DeviceModelID: k.DeviceModelID},
		})
		var c, w *errcode.Error
		if !errors.As(computed, &c) || !errors.As(created, &w) || c.Msg != w.Msg || c.Kind != w.Kind {
			t.Errorf("%s: compute = %v, create = %v, want the same error", name, computed, created)
		}
	}
}

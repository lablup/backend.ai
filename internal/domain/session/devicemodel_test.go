package session_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/session"
)

func TestResolveTakesADeviceModelWithAGPURequestOnly(t *testing.T) {
	t.Parallel()
	image := entity.NewID[entity.ImageKind](uuid.Must(uuid.NewV7()))
	model := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	size := int32(2)
	create := func(gpu ...session.SlotInput) (session.Plan, error) {
		return session.CreateInput{
			ClusterSize: &size,
			KernelGroup: session.KernelGroupInput{
				ImageID: &image, DeviceModelID: &model, Resources: append([]session.SlotInput{{SlotName: "cpu", Quantity: "1"}}, gpu...),
			},
		}.Resolve(session.Defaults{}, nil, "s")
	}
	for _, name := range []string{session.SlotCudaMem, session.SlotCudaShares, session.SlotCudaDevice} {
		p, err := create(session.SlotInput{SlotName: name, Quantity: "1"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, g := range p.Groups {
			if g.DeviceModelID == nil || *g.DeviceModelID != model {
				t.Errorf("%s: model of group %s = %v, want %v", name, g.Role, g.DeviceModelID, model)
			}
		}
	}
	_, err := create()
	wantInvalid(t, err)
	_, err = create(session.SlotInput{SlotName: session.SlotCudaMem, Quantity: "0"})
	wantInvalid(t, err)

	_, err = session.CreateInput{
		KernelGroup:  session.KernelGroupInput{DeviceModelID: &model},
		KernelGroups: []session.KernelGroupInput{{Role: session.MainRole}},
	}.Groups()
	wantInvalid(t, err)
}

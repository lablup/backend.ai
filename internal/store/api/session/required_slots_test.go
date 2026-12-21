package sessionstore_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// A new install has cpu and mem as required slots (migration 0073): a kernel group that leaves
// one out is refused, and one that asks both is made.
func TestCreateRequiresCPUAndMemoryAsOnAnInstall(t *testing.T) {
	e := newEnv(t)
	e.provision(t)
	e.Exec(t, `UPDATE resource_slot_types SET required = true WHERE slot_name IN ('cpu', 'mem')`)
	image := entity.NewID[entity.ImageKind](e.Image)
	create := func(name string, resources ...session.SlotInput) error {
		_, err := e.store.Create(e.admin, session.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name,
			ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
			KernelGroup:     session.KernelGroupInput{ImageID: &image, Resources: resources},
		})
		return err
	}

	err := create("no-mem", slot("cpu", "1"))
	wantKind(t, err, errcode.InvalidInput)
	if err == nil || !strings.Contains(err.Error(), "does not request the required slot mem") {
		t.Fatalf("a request without mem = %v, want the required slot mem named", err)
	}
	if err := create("both", slot("cpu", "1"), slot("mem", "1073741824")); err != nil {
		t.Fatalf("a request of cpu and mem = %v, want it made", err)
	}
}

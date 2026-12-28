package sessionstore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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

// A request that names no resource takes those of the session profile, and is judged by them.
func TestCreateRefusesZeroOfARequiredSlotFromAProfile(t *testing.T) {
	e := newEnv(t)
	e.provision(t)
	e.Exec(t, `UPDATE resource_slot_types SET required = true WHERE slot_name IN ('cpu', 'mem')`)
	var profile uuid.UUID
	e.Scan(t, &profile, `INSERT INTO session_profiles (name, kernel_image_id) VALUES ('zero', @image) RETURNING id`, pgx.NamedArgs{"image": e.Image})
	e.Exec(t, `INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity)
		SELECT @id, t.id, CASE t.slot_name WHEN 'cpu' THEN 0 ELSE 1073741824 END FROM resource_slot_types t WHERE t.slot_name IN ('cpu', 'mem')`,
		pgx.NamedArgs{"id": profile})
	e.Exec(t, `UPDATE resource_groups SET session_profile_id = @id WHERE id = @group`, pgx.NamedArgs{"id": profile, "group": e.Group})

	name := "from-profile"
	_, err := e.store.Create(e.admin, session.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name,
		ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
	})
	wantKind(t, err, errcode.InvalidInput)
	if err == nil || !strings.Contains(err.Error(), "required resource slot cpu is requested as 0") {
		t.Fatalf("a request of the profile = %v, want the required slot cpu named", err)
	}
}

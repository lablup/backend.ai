package sessionstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// deviceModel inserts a device model with a device of each agent; gone marks the devices gone.
func (e *env) deviceModel(t *testing.T, gone bool, agents ...uuid.UUID) devicemodelentity.DeviceModelID {
	t.Helper()
	var id uuid.UUID
	e.Scan(t, &id, `INSERT INTO device_models (display_name, memory) VALUES ('H100', 80) RETURNING id`)
	for _, agent := range agents {
		e.Exec(t, `INSERT INTO agent_devices (agent_id, device_model_id, device_uuid, driver, pool, device_name, memory, gone_at)
			VALUES (@p1, @p2, gen_random_uuid()::text, 'gpu.nvidia.com', 'node', 'gpu-0', 80, CASE WHEN @p3 THEN now() END)`,
			pgx.NamedArgs{"p1": agent, "p2": id, "p3": gone})
	}
	return entity.NewID[devicemodelentity.Kind](id)
}

// A create keeps the device model of each kernel group, takes a model recorded on an agent of the
// resource group only, gone devices included, and the database keeps a requested model.
func TestCreateStoresTheRequestedDeviceModel(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	user := entity.RuntimeID{Type: entity.UserKind{}.Type(), UUID: e.User}
	domain := entity.RuntimeID{Type: entity.DomainKind{}.Type(), UUID: e.Domain}
	if err := pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, user, []entity.RuntimeID{domain})
	}); err != nil {
		t.Fatal(err)
	}
	agent := e.GPUAgent(t, e.Group, 2, "42949672960")
	other := e.GPUAgent(t, e.NewGroup(t, true), 2, "42949672960")
	present := e.deviceModel(t, false, agent)
	gone := e.deviceModel(t, true, agent)
	elsewhere := e.deviceModel(t, false, other)
	unrecorded := e.deviceModel(t, false)
	unknown := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))

	image := entity.NewID[entity.ImageKind](e.Image)
	create := func(name string, model *devicemodelentity.DeviceModelID) (session.Session, error) {
		return e.store.Create(e.admin, session.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name,
			ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
			KernelGroup: session.KernelGroupInput{
				ImageID: &image, DeviceModelID: model, Resources: []session.SlotInput{slot("cpu", "1"), slot("cuda.device", "1")},
			},
		})
	}
	for name, model := range map[string]*devicemodelentity.DeviceModelID{"present": &present, "gone": &gone, "none": nil} {
		s, err := create(name, model)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		groups, err := e.store.KernelGroups(e.admin, s.ID)
		if err != nil || len(groups) != 1 {
			t.Fatalf("%s: groups = %+v, %v", name, groups, err)
		}
		got := groups[0].DeviceModelID
		if (got == nil) != (model == nil) || (got != nil && *got != *model) {
			t.Errorf("%s: device model = %v, want %v", name, got, model)
		}
	}
	for name, model := range map[string]devicemodelentity.DeviceModelID{"elsewhere": elsewhere, "unrecorded": unrecorded, "unknown": unknown} {
		_, err := create(name, &model)
		wantKind(t, err, errcode.InvalidInput)
	}
	var n int32
	e.Scan2(t, &n, `SELECT count(*) FROM sessions WHERE project_id = @p1`, pgx.NamedArgs{"p1": e.Project})
	if n != 3 {
		t.Errorf("sessions = %d, want 3", n)
	}

	e.Exec(t, `DELETE FROM agent_devices WHERE device_model_id = @p1`, pgx.NamedArgs{"p1": present.UUID()})
	if _, err := e.Pool.Exec(t.Context(), `DELETE FROM device_models WHERE id = $1`, present.UUID()); err == nil {
		t.Error("a requested device model was deleted")
	}
}

// A create locks the device models of its kernel groups in the order of their ids, whatever the
// order of the groups, so a merge that locks them in that order cannot deadlock with it.
func TestCreateLocksTheDeviceModelsInTheOrderOfTheirIDs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.provision(t)
	agent := e.GPUAgent(t, e.Group, 2, "42949672960")
	first, second := e.deviceModel(t, false, agent), e.deviceModel(t, false, agent)
	if first.String() > second.String() {
		first, second = second, first
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	// A merge that holds the first device model and has yet to lock the second.
	merge, err := e.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = merge.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := merge.Exec(ctx, `SELECT 1 FROM device_models WHERE id = $1 FOR UPDATE`, first.UUID()); err != nil {
		t.Fatal(err)
	}

	image, name := entity.NewID[entity.ImageKind](e.Image), "two-models"
	group := func(role string, model devicemodelentity.DeviceModelID) session.KernelGroupInput {
		return session.KernelGroupInput{
			Role: role, ImageID: &image, DeviceModelID: &model,
			Resources: []session.SlotInput{slot("cpu", "1"), slot("cuda.device", "1")},
		}
	}
	mode := session.MultiNode
	done := make(chan error, 1)
	go func() {
		_, err := e.store.Create(e.admin, session.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.Project), Name: &name, ClusterMode: &mode,
			ResourceGroupID: ptr(entity.NewID[entity.ResourceGroupKind](e.Group)),
			KernelGroups:    []session.KernelGroupInput{group("main", second), group("worker", first)},
		})
		done <- err
	}()
	for waiting := 0; waiting == 0; {
		select {
		case err := <-done:
			t.Fatalf("the create did not wait for the lock: %v", err)
		default:
		}
		if err := e.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := merge.Exec(ctx, `SELECT 1 FROM device_models WHERE id = $1 FOR UPDATE NOWAIT`, second.UUID()); err != nil {
		t.Fatalf("the create holds the second device model while it waits for the first: %v", err)
	}
	if err := merge.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

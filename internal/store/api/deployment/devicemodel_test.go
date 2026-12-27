package deploymentstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// gpuSlot registers the slot cuda.device and returns a request of one device.
func (e *env) gpuSlot(t *testing.T) deployment.SlotInput {
	t.Helper()
	e.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT (slot_name) DO NOTHING`, session.SlotCudaDevice)
	return deployment.SlotInput{SlotName: session.SlotCudaDevice, Quantity: "1"}
}

// deviceModel inserts a device model with a device of each agent.
func (e *env) deviceModel(t *testing.T, agents ...uuid.UUID) devicemodelentity.DeviceModelID {
	t.Helper()
	id := e.scan(t, `INSERT INTO device_models (display_name, memory) VALUES ('H100', 80) RETURNING id`)
	model := entity.NewID[devicemodelentity.Kind](id)
	for _, agent := range agents {
		e.deviceModelDevice(t, model, agent)
	}
	return model
}

// deviceModelDevice records a device of the model on the agent.
func (e *env) deviceModelDevice(t *testing.T, model devicemodelentity.DeviceModelID, agent uuid.UUID) {
	t.Helper()
	e.exec(t, `INSERT INTO agent_devices (agent_id, device_model_id, device_uuid, driver, pool, device_name, memory)
		VALUES ($1, $2, gen_random_uuid()::text, 'gpu.nvidia.com', 'node', gen_random_uuid()::text, 80)`, agent, model.UUID())
}

// The first revision keeps the device model, and a revision of a model the resource group does
// not have is added but not activated.
func TestRevisionsKeepTheDeviceModelOfTheResourceGroup(t *testing.T) {
	e := newEnv(t)
	gpu := e.gpuSlot(t)
	agent := e.scan(t, `INSERT INTO agents (name, resource_group_id, version, architecture)
		VALUES ('gpu-agent', $1, '1', 'x86_64') RETURNING id`, e.group)
	here, elsewhere := e.deviceModel(t, agent), e.deviceModel(t)
	unknown := entity.NewID[devicemodelentity.Kind](uuid.Must(uuid.NewV7()))
	image := e.image(t)
	revision := func(model *devicemodelentity.DeviceModelID, slots ...deployment.SlotInput) deployment.RevisionInput {
		in := revisionOfPorts(image)
		in.DeviceModelID, in.Slots = model, slots
		return in
	}
	create := func(name string, in deployment.RevisionInput) (deployment.Deployment, error) {
		return e.store.Create(e.admin, deployment.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
			Name: name, Revision: in,
		}, deployment.ModelFile{})
	}
	for name, in := range map[string]deployment.RevisionInput{
		"no GPU request": revision(&here),
		"zero GPU":       revision(&here, deployment.SlotInput{SlotName: session.SlotCudaDevice, Quantity: "0"}),
		"unknown model":  revision(&unknown, gpu),
		"elsewhere":      revision(&elsewhere, gpu),
	} {
		_, err := create(name, in)
		wantKind(t, err, errcode.InvalidInput)
	}
	if n := e.count(t, `SELECT count(*) FROM deployments`); n != 0 {
		t.Fatalf("deployments of the refused creations = %d, want 0", n)
	}

	got, err := create("web", revision(&here, gpu))
	if err != nil {
		t.Fatal(err)
	}
	var first uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT target_revision_id FROM deployments WHERE id = $1`, got.ID.UUID()).Scan(&first); err != nil {
		t.Fatal(err)
	}
	read, err := e.store.GetRevision(e.admin, entity.NewFieldID[deployment.RevisionKind](first))
	if err != nil || read.DeviceModelID == nil || *read.DeviceModelID != here {
		t.Fatalf("the first revision = %+v, %v, want the device model %v", read.DeviceModelID, err, here)
	}

	add := func(model *devicemodelentity.DeviceModelID, activate bool) (deployment.Revision, error) {
		in := revision(model, gpu)
		in.Activate = activate
		return e.store.AddRevision(e.admin, deployment.AddRevisionInput{DeploymentID: got.ID, Revision: in}, deployment.ModelFile{})
	}
	target := func() uuid.UUID {
		return e.scan(t, `SELECT target_revision_id FROM deployments WHERE id = $1`, got.ID.UUID())
	}
	_, err = add(&elsewhere, true)
	wantKind(t, err, errcode.InvalidInput)
	added, err := add(&elsewhere, false)
	if err != nil || added.DeviceModelID == nil || *added.DeviceModelID != elsewhere {
		t.Fatalf("a revision added without activation = %+v, %v", added.DeviceModelID, err)
	}
	_, err = e.store.ActivateRevision(e.admin, deployment.ActivateInput{DeploymentID: got.ID, RevisionID: added.ID})
	wantKind(t, err, errcode.InvalidInput)
	if now := target(); now != first {
		t.Errorf("target = %s after the refused activations, want %s", now, first)
	}
	plain, err := add(nil, false)
	if err != nil || plain.DeviceModelID != nil {
		t.Fatalf("a revision with no device model = %+v, %v", plain.DeviceModelID, err)
	}
}

func TestModelRevisionsKeepTheDeviceModel(t *testing.T) {
	e := newEnv(t)
	gpu := e.gpuSlot(t)
	agent := e.scan(t, `INSERT INTO agents (name, resource_group_id, version, architecture)
		VALUES ('gpu-agent', $1, '1', 'x86_64') RETURNING id`, e.group)
	here, elsewhere := e.deviceModel(t, agent), e.deviceModel(t)

	in := e.modelInput(t)
	in.Revision.DeviceModelID, in.Revision.Slots = &here, []deployment.SlotInput{gpu}
	made, err := e.store.CreateModel(e.admin, in, deployment.ModelFile{})
	if err != nil {
		t.Fatal(err)
	}
	kept := func(table string, model devicemodelentity.DeviceModelID) int {
		return e.count(t, `SELECT count(*) FROM `+table+` WHERE device_model_id = $1`, model.UUID())
	}
	if kept("model_revisions", here) != 1 || kept("deployment_revisions", here) != 1 {
		t.Fatal("the first model revision and its deployment revision keep the device model")
	}

	next := in.Revision
	next.DeviceModelID = &elsewhere
	id := entity.NewID[modeldeployment.Kind](made.ID.UUID())
	added, err := e.store.AddModelRevision(e.admin, deployment.AddModelRevisionInput{ModelDeploymentID: id, Revision: next}, deployment.ModelFile{})
	if err != nil || added.DeviceModelID == nil || *added.DeviceModelID != elsewhere {
		t.Fatalf("a model revision added without activation = %+v, %v", added.DeviceModelID, err)
	}
	_, err = e.store.ActivateModelRevision(e.admin, deployment.ActivateModelInput{ModelDeploymentID: id, RevisionID: added.ID})
	wantKind(t, err, errcode.InvalidInput)
}

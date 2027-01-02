package deploymentstoretest

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Image inserts a ready image and returns its id.
func (w *World) Image(t *testing.T) entity.ImageID {
	t.Helper()
	name := "img" + suffix()
	id := w.scan(t, `WITH r AS (INSERT INTO container_registries (registry_name, url, type) VALUES (@name, @url, 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM r RETURNING id)
		INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT @name, 'registry.example.com', 'lib', @name, 'latest', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json FROM n
		RETURNING id`, pgx.NamedArgs{"name": name, "url": "https://" + name + ".example.com"})
	return entity.NewID[entity.ImageKind](id)
}

// ModelFolder inserts a ready folder of the project and returns its id.
func (w *World) ModelFolder(t *testing.T) entity.VFolderID {
	t.Helper()
	id := w.scan(t, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('model'||@suffix::text, @project, '/mnt/model', 'user:x', 'model', false, 'rw', 'ready') RETURNING id`, pgx.NamedArgs{"project": w.Project, "suffix": suffix()})
	return entity.NewID[entity.VFolderKind](id)
}

func (w *World) RevisionInput(t *testing.T, image entity.ImageID, folder entity.VFolderID) deployment.RevisionInput {
	t.Helper()
	variant := entity.NewID[entity.RuntimeVariantKind](w.Variant)
	return deployment.RevisionInput{RuntimeVariantID: &variant, ImageID: &image, ModelMount: &deployment.ModelMountInput{VFolderID: folder}}
}

// ModelInput is the input of a model deployment of the variant of the env, whose default
// definition gives a port, a health check, a command and a pre-start action.
func (w *World) ModelInput(t *testing.T) deployment.CreateInput {
	t.Helper()
	const update = `UPDATE runtime_variants SET metrics_port = 9100, metrics_path = '/metrics', default_model_definition = @definition WHERE id = @id`
	definition := `{"models":[{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"serve {model_path}",
		  "health_check":{"enable":true},"pre_start_actions":[{"action":"mkdir","args":{"path":"/tmp/x"}}]}}]}`
	w.exec(t, update, pgx.NamedArgs{"id": w.Variant, "definition": definition})
	return deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](w.Project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](w.Group), Name: "model",
		Revision: w.RevisionInput(t, w.Image(t), w.ModelFolder(t)),
	}
}

func (w *World) Preset(t *testing.T, target, key string) entity.RuntimeVariantPresetID {
	t.Helper()
	id := w.scan(t, `INSERT INTO runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key)
		VALUES (@variant, @name, 100, @target, 'str', @key) RETURNING id`, pgx.NamedArgs{"variant": w.Variant, "name": "p" + suffix(), "target": target, "key": key})
	return entity.NewID[entity.RuntimeVariantPresetKind](id)
}

// GPUSlot registers the slot cuda.device and returns a request of one device.
func (w *World) GPUSlot(t *testing.T) deployment.SlotInput {
	t.Helper()
	w.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES (@slot, 'count') ON CONFLICT (slot_name) DO NOTHING`, pgx.NamedArgs{"slot": session.SlotCudaDevice})
	return deployment.SlotInput{SlotName: session.SlotCudaDevice, Quantity: "1"}
}

// DeviceModel inserts a device model with a device of each agent.
func (w *World) DeviceModel(t *testing.T, agents ...uuid.UUID) devicemodelentity.DeviceModelID {
	t.Helper()
	id := w.scan(t, `INSERT INTO device_models (display_name, memory) VALUES ('H100', 80) RETURNING id`, nil)
	model := entity.NewID[devicemodelentity.Kind](id)
	for _, agent := range agents {
		w.DeviceModelDevice(t, model, agent)
	}
	return model
}

// DeviceModelDevice records a device of the model on the agent.
func (w *World) DeviceModelDevice(t *testing.T, model devicemodelentity.DeviceModelID, agent uuid.UUID) {
	t.Helper()
	w.exec(t, `INSERT INTO agent_devices (agent_id, device_model_id, device_uuid, driver, pool, device_name, memory)
		VALUES (@agent, @model, gen_random_uuid()::text, 'gpu.nvidia.com', 'node', gen_random_uuid()::text, 80)`, pgx.NamedArgs{"agent": agent, "model": model.UUID()})
}

// Frontend is an ingress frontend on the port in the default ingress gateway group of the
// purpose.
func (w *World) Frontend(t *testing.T, purpose string, port int) deployment.FrontendInput {
	t.Helper()
	id := w.scan(t, `SELECT id FROM ingress_gateway_groups WHERE is_default AND purpose = @purpose`, pgx.NamedArgs{"purpose": purpose})
	return deployment.FrontendInput{GroupID: entity.NewID[ingressgatewaygroupentity.Kind](id), TargetPort: port}
}

// PlainComponent is a deployment component with the ports given.
func (w *World) PlainComponent(t *testing.T, name string, ports []int32, dependsOn ...string) deployment.DeploymentGroupComponentInput {
	t.Helper()
	image := w.Image(t)
	rev := deployment.RevisionInput{ImageID: &image}
	for _, p := range ports {
		rev.Ports = append(rev.Ports, deployment.Port{Port: p, Protocol: deployment.PortHTTP})
	}
	return deployment.DeploymentGroupComponentInput{
		Name: name, Kind: deployment.ComponentDeployment, DependsOn: dependsOn,
		Create: deployment.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](w.Project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](w.Group),
			Name: name, Revision: rev,
		},
	}
}

func (w *World) ModelComponent(t *testing.T, name string, dependsOn ...string) deployment.DeploymentGroupComponentInput {
	t.Helper()
	in := w.ModelInput(t)
	in.Name = name
	return deployment.DeploymentGroupComponentInput{Name: name, Kind: deployment.ComponentModelDeployment, Create: in, DependsOn: dependsOn}
}

func (w *World) GroupOf(t *testing.T, name string, components ...deployment.DeploymentGroupComponentInput) deployment.CreateDeploymentGroupInput {
	t.Helper()
	return deployment.CreateDeploymentGroupInput{ProjectID: entity.NewID[entity.ProjectKind](w.Project), Name: name, Components: components}
}

// SpecInputs are a model component and a deployment component of which every value differs from
// its default.
func (w *World) SpecInputs(t *testing.T) (deployment.DeploymentGroupComponentInput, deployment.DeploymentGroupComponentInput) {
	t.Helper()
	count, limit, strategy := int32(3), int32(4), deployment.StrategyBlueGreen
	callback, startup, bootstrap, destination, subpath := "https://example.com/done", "sleep 1", "echo ready", "/data", "sub"
	slot := "test.slot" + suffix()
	w.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES (@slot, 'count')`, pgx.NamedArgs{"slot": slot})
	agent := entity.NewID[entity.AgentKind](w.scan(t, `INSERT INTO agents (name, resource_group_id, version, architecture)
		VALUES (@name, @group, '1', 'x86_64') RETURNING id`, pgx.NamedArgs{"name": "a" + suffix(), "group": w.Group}))
	slots := []deployment.SlotInput{{SlotName: slot, Quantity: "1.5"}, w.GPUSlot(t)}
	device := w.DeviceModel(t, agent.UUID())

	model := w.ModelComponent(t, "model")
	permission, definition, modelSubpath := "ro", "conf/model.yaml", "weights"
	mount := model.Create.Revision.ModelMount
	mount.Permission, mount.DefinitionPath, mount.Subpath = &permission, &definition, &modelSubpath
	model.Create.Frontends = []deployment.FrontendInput{w.Frontend(t, "public", 8000)}
	preset := w.scan(t, `INSERT INTO deployment_revision_presets (runtime_variant_id, name, rank, image_id, resource_opts, environ)
		VALUES (@variant, 'spec', 1, @image, '{"shmem":"1g"}', '{"FROM_PRESET":"yes"}') RETURNING id`, pgx.NamedArgs{"variant": w.Variant, "image": model.Create.Revision.ImageID.UUID()})
	presetID := entity.NewID[entity.DeploymentPresetKind](preset)
	extra := []deployment.MountInput{{VFolderID: w.ModelFolder(t), Destination: &destination, Subpath: &subpath}}
	in := &model.Create
	in.ReplicaCount, in.RevisionHistoryLimit, in.Strategy = &count, &limit, &strategy
	in.StrategySettings = json.RawMessage(`{"auto_promote":true,"promote_delay_seconds":30}`)
	in.Tags, in.AgentIDs = []string{"a", "b"}, []entity.AgentID{agent}
	in.Revision.PresetID, in.Revision.Slots, in.Revision.Mounts = &presetID, slots, extra
	in.Revision.Environ = json.RawMessage(`{"KEY":"value"}`)
	in.Revision.CallbackURL, in.Revision.DeviceModelID = &callback, &device
	in.Revision.PresetValues = []deployment.PresetValueInput{{RuntimeVariantPresetID: w.Preset(t, "env", "TUNE"), Value: "1x"}}

	plain := w.PlainComponent(t, "web", []int32{8000, 8001})
	in = &plain.Create
	in.Frontends = []deployment.FrontendInput{w.Frontend(t, "public", 8001)}
	in.ReplicaCount, in.RevisionHistoryLimit, in.Strategy = &count, &limit, &strategy
	in.StrategySettings, in.AgentIDs = json.RawMessage(`{"auto_promote":true}`), []entity.AgentID{agent}
	in.Revision.Slots, in.Revision.Mounts, in.Revision.DeviceModelID = slots, extra, &device
	in.Revision.HealthCheck = &deployment.HealthCheckInput{Port: 8001}
	in.Revision.StartupCommand, in.Revision.BootstrapScript = &startup, &bootstrap

	return model, plain
}

// DefinitionFile is the model definition file the model component of SpecInputs names.
func DefinitionFile() map[string]deployment.ModelFile {
	return map[string]deployment.ModelFile{"model": {Asked: true, Definition: json.RawMessage(`{"models":[{"service":{"port":8000,"start_command":"serve"}}]}`)}}
}

// ProfileOfEveryContent gives every image a command and a service port, and the project a
// session profile that sets every value of the content of a revision, each unlike the others:
// uid 2000, main gid 3000, supplementary gid 4000, sudo and the delimiters [[ ]].
func (w *World) ProfileOfEveryContent(t *testing.T) {
	t.Helper()
	w.exec(t, `UPDATE images SET entrypoint = '{/run}', cmd = '{serve}', labels = '{"ai.backend.service-ports":"web:http:8000"}'`, nil)
	id := w.scan(t, `INSERT INTO session_profiles (name, container_uid, container_main_gid, supplementary_gids, use_sudo, interpolation_delimiters)
		VALUES ('content'||@suffix::text, 2000, 3000, '{4000}', true, '[{"start":"[[","end":"]]"}]') RETURNING id`, pgx.NamedArgs{"suffix": suffix()})
	w.exec(t, `UPDATE projects SET session_profile_id = @profile WHERE id = @project`, pgx.NamedArgs{"profile": id, "project": w.Project})
}

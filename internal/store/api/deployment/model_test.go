package deploymentstore_test

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// noFile is a model folder that was looked at and holds no definition file.
func noFile() deployment.ModelFile { return deployment.ModelFile{Asked: true} }

// modelInput is the input of a model deployment of the variant of the env, whose default
// definition gives a port, a health check, a command and a pre-start action.
func (e *env) modelInput(t *testing.T) deployment.CreateInput {
	t.Helper()
	e.exec(t, `UPDATE runtime_variants SET metrics_port = 9100, metrics_path = '/metrics', default_model_definition = $2 WHERE id = $1`, e.variant,
		`{"models":[{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"serve {model_path}",
		  "health_check":{"enable":true},"pre_start_actions":[{"action":"mkdir","args":{"path":"/tmp/x"}}]}}]}`)
	return deployment.CreateInput{
		ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group), Name: "model",
		Revision: e.revisionInput(t, e.image(t), e.modelFolder(t)),
	}
}

func (e *env) preset(t *testing.T, target, key string) entity.RuntimeVariantPresetID {
	t.Helper()
	id := e.scan(t, `INSERT INTO runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key)
		VALUES ($1, $2, 100, $3, 'str', $4) RETURNING id`, e.variant, "p"+suffix(), target, key)
	return entity.NewID[entity.RuntimeVariantPresetKind](id)
}

func TestCreateModelWritesTheModelRevisionAndTheDeploymentRevision(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	in.Revision.PresetValues = []deployment.PresetValueInput{
		{RuntimeVariantPresetID: e.preset(t, "env", "MODE"), Value: "fast"},
		{RuntimeVariantPresetID: e.preset(t, "args", "--max-len"), Value: "10"},
	}
	in.Revision.Environ = []byte(`{"A":"1"}`)
	got, err := e.store.CreateModel(e.admin, in, noFile())
	if err != nil {
		t.Fatal(err)
	}
	id := got.ID.UUID()
	if e.wake.n.Load() != 1 || got.CurrentRevisionID != nil {
		t.Fatalf("notifications = %d, current revision = %v", e.wake.n.Load(), got.CurrentRevisionID)
	}

	d, err := e.store.Get(e.admin, entity.NewID[entity.DeploymentKind](id))
	if err != nil || d.ManagedBy == nil || *d.ManagedBy != deployment.ManagerModelDeployment || d.TargetRevisionID == nil {
		t.Fatalf("deployment = %+v, %v", d, err)
	}
	rev, err := e.store.GetRevision(e.admin, entity.NewFieldID[deployment.RevisionKind](*d.TargetRevisionID))
	if err != nil {
		t.Fatal(err)
	}
	command := "cd /models && {\nserve /models --max-len 10\n}"
	if rev.StartupCommand == nil || *rev.StartupCommand != command || rev.BootstrapScript == nil || *rev.BootstrapScript != "mkdir -p -- /tmp/x" {
		t.Fatalf("command = %v, bootstrap = %v", rev.StartupCommand, rev.BootstrapScript)
	}
	if rev.ModelMount == nil || rev.RuntimeVariantID == nil || rev.ModelDefinition != nil || len(rev.PresetValues) != 2 {
		t.Fatalf("the deployment revision answers the model values: %+v", rev)
	}
	if n := e.count(t, `SELECT count(*) FROM deployment_revisions WHERE id = $1 AND runtime_variant_id IS NULL AND model_vfolder_id IS NULL`, *d.TargetRevisionID); n != 1 {
		t.Fatal("the deployment revision keeps a model column")
	}
	wantPorts := []deployment.Port{{Port: 8000, Protocol: deployment.PortPreopen}, {Port: 9100, Protocol: deployment.PortPreopen}}
	if !slices.Equal(rev.Ports, wantPorts) || rev.HealthCheck == nil || rev.HealthCheck.Port != 8000 || rev.MetricsEndpoint == nil || rev.MetricsEndpoint.Port != 9100 {
		t.Fatalf("serving = %v %+v %+v", rev.Ports, rev.HealthCheck, rev.MetricsEndpoint)
	}
	if len(rev.Mounts) != 1 || *rev.Mounts[0].Destination != "/models" || rev.Mounts[0].Permission != deployment.MountReadOnly {
		t.Fatalf("mounts = %+v", rev.Mounts)
	}
	var environ string
	const sql = `SELECT concat_ws(' ', environ::jsonb->>'MODE', environ::jsonb->>'A', environ::jsonb->>'BACKEND_MODEL_NAME') FROM deployment_revisions WHERE id = $1`
	if err := e.pool.QueryRow(t.Context(), sql, *d.TargetRevisionID).Scan(&environ); err != nil || environ != "fast 1 model" {
		t.Fatalf("environ = %q, %v", environ, err)
	}

	page, err := e.store.SearchModelRevisions(e.admin, got.ID, query.Page{}, query.Skip{})
	if err != nil || page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("revisions = %+v, %v", page, err)
	}
	m := page.Items[0]
	if m.RevisionNumber != 1 || m.DeploymentRevisionID == nil || m.DeploymentRevisionID.UUID() != *d.TargetRevisionID {
		t.Fatalf("model revision = %+v", m)
	}
	if m.RuntimeVariantID == nil || m.ModelMount.Destination != "/models" || len(m.PresetValues) != 2 || string(m.Environ) != `{"A": "1"}` || m.ModelDefinitionOverride != nil {
		t.Fatalf("model revision keeps the values: %+v environ %s", m, m.Environ)
	}
	bulk, err := e.store.BulkGetModelRevision(e.admin, []deployment.ModelRevisionID{m.ID, entity.NewFieldID[deployment.ModelRevisionKind](uuid.Must(uuid.NewV7()))})
	if err != nil || len(bulk.Successes) != 1 || len(bulk.Failed) != 1 {
		t.Fatalf("bulk = %+v, %v", bulk, err)
	}

	// The current revision follows the current revision of the primary replica group.
	e.exec(t, `UPDATE replica_groups SET current_revision_id = $2 WHERE deployment_id = $1`, id, *d.TargetRevisionID)
	read, err := e.store.GetModel(e.admin, got.ID)
	if err != nil || read.CurrentRevisionID == nil || *read.CurrentRevisionID != m.ID {
		t.Fatalf("current revision = %v, %v", read.CurrentRevisionID, err)
	}
}

func TestCreateModelThatFailsLeavesNoRow(t *testing.T) {
	e := newEnv(t)
	for name, change := range map[string]func(*deployment.CreateInput){
		"a definition that breaks a rule": func(in *deployment.CreateInput) {
			in.Revision.ModelDefinition = []byte(`{"models":[{"service":{"pre_start_actions":[{"action":"write_tempfile"}]}}]}`)
		},
		"a route port the definition has not": func(in *deployment.CreateInput) { in.RoutePort = new(int32(1)) },
		"no model folder":                     func(in *deployment.CreateInput) { in.Revision.ModelMount = nil },
	} {
		in := e.modelInput(t)
		change(&in)
		_, err := e.store.CreateModel(e.admin, in, noFile())
		wantKind(t, err, errcode.InvalidInput)
		for _, table := range []string{"deployments", "model_deployments", "model_revisions", "deployment_revisions", "replica_groups"} {
			if n := e.count(t, `SELECT count(*) FROM `+table); n != 0 {
				t.Errorf("%s: %s has %d rows", name, table, n)
			}
		}
	}
	if e.wake.n.Load() != 0 {
		t.Fatal("a refused create does not wake the worker")
	}
}

// grantedUser is a user that holds the permission on each type in the project.
func (e *env) grantedUser(t *testing.T, grants map[entity.Type]rbac.Permission) context.Context {
	t.Helper()
	var out []roleGrant
	for typ, p := range grants {
		out = append(out, roleGrant{ScopeType: entity.ProjectKind{}.Type(), ScopeID: e.project, On: typ, Perm: p})
	}
	user := e.newUser(t)
	// What a user creates is in the scope of the user too.
	e.provision(t, entity.NewID[entity.UserKind](user).Runtime())
	return e.userWithRole(t, user, out...)
}

func TestModelDeploymentPermissions(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	project := in.ProjectID.Runtime()
	e.provisionIn(t, in.Revision.ImageID.Runtime(), project)
	e.provisionIn(t, in.Revision.ModelMount.VFolderID.Runtime(), project)
	references := map[entity.Type]rbac.Permission{entity.ImageKind{}.Type(): rbac.PermissionRead, entity.VFolderKind{}.Type(): rbac.PermissionRead}
	with := func(typ entity.Type, p rbac.Permission) context.Context {
		grants := map[entity.Type]rbac.Permission{typ: p}
		for k, v := range references {
			grants[k] = v
		}
		return e.grantedUser(t, grants)
	}

	_, err := e.store.CreateModel(with(deployment.Type(), rbac.PermissionCreate), in, noFile())
	wantKind(t, err, errcode.Forbidden)
	_, err = e.store.CreateModel(with(modeldeployment.Kind{}.Type(), rbac.PermissionRead), in, noFile())
	wantKind(t, err, errcode.Forbidden)
	got, err := e.store.CreateModel(with(modeldeployment.Kind{}.Type(), rbac.PermissionCreate), in, noFile())
	if err != nil {
		t.Fatal(err)
	}

	id := entity.NewID[entity.DeploymentKind](got.ID.UUID())
	page, err := e.store.SearchModelRevisions(e.admin, got.ID, query.Page{}, query.Skip{})
	if err != nil {
		t.Fatal(err)
	}
	revisions := []deployment.ModelRevisionID{page.Items[0].ID}

	reader := e.grantedUser(t, map[entity.Type]rbac.Permission{modeldeployment.Kind{}.Type(): rbac.PermissionRead})
	if _, err := e.store.GetModel(reader, got.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(reader, id); err != nil {
		t.Fatal(err)
	}
	if res, err := e.store.BulkGetModelRevision(reader, revisions); err != nil || len(res.Successes) != 1 {
		t.Fatalf("model revisions = %+v, %v", res, err)
	}

	other := e.grantedUser(t, map[entity.Type]rbac.Permission{deployment.Type(): rbac.PermissionRead})
	_, err = e.store.GetModel(other, got.ID)
	wantKind(t, err, errcode.Forbidden)
	_, err = e.store.Get(other, id)
	wantKind(t, err, errcode.Forbidden)
	_, err = e.store.SearchModelRevisions(other, got.ID, query.Page{}, query.Skip{})
	wantKind(t, err, errcode.Forbidden)
	if res, err := e.store.BulkGetModelRevision(other, revisions); err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 {
		t.Fatalf("model revisions = %+v, %v", res, err)
	}
}

// A failure of the last write leaves nothing of the earlier ones.
func TestCreateModelIsOneTransaction(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	e.exec(t, `CREATE FUNCTION refuse_model_revisions() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'closed'; END $$`)
	e.exec(t, `CREATE TRIGGER refuse_model_revisions BEFORE INSERT ON model_revisions FOR EACH ROW EXECUTE FUNCTION refuse_model_revisions()`)
	nodes := e.count(t, `SELECT count(*) FROM virtual_entities`)
	if _, err := e.store.CreateModel(e.admin, in, noFile()); err == nil {
		t.Fatal("expected an error")
	}
	for _, table := range []string{"deployments", "model_deployments", "model_revisions", "deployment_revisions", "replica_groups", "session_groups"} {
		if n := e.count(t, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("%s has %d rows", table, n)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities`); n != nodes || e.wake.n.Load() != 0 {
		t.Errorf("graph nodes = %d, want %d; notifications = %d", n, nodes, e.wake.n.Load())
	}
}

// The model revision keeps what the revision preset filled, so a purge of the preset takes
// nothing of it.
func TestCreateModelKeepsTheValuesOfThePreset(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	mode := e.preset(t, "env", "MODE")
	preset := e.scan(t, `INSERT INTO deployment_revision_presets (runtime_variant_id, name, rank, image_id, resource_opts, model_definition)
		VALUES ($1, 'kept', 1, $2, '{}', '{"models":[{"service":{"port":8001}}]}') RETURNING id`, e.variant, in.Revision.ImageID.UUID())
	e.exec(t, `INSERT INTO deployment_revision_preset_values (deployment_revision_preset_id, runtime_variant_preset_id, value) VALUES ($1, $2, 'fast')`, preset, mode.UUID())
	id := entity.NewID[entity.DeploymentPresetKind](preset)
	in.Revision = deployment.RevisionInput{PresetID: &id, ModelMount: in.Revision.ModelMount}
	got, err := e.store.CreateModel(e.admin, in, noFile())
	if err != nil {
		t.Fatal(err)
	}
	e.exec(t, `DELETE FROM deployment_revision_presets WHERE id = $1`, preset)
	page, err := e.store.SearchModelRevisions(e.admin, got.ID, query.Page{}, query.Skip{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("revisions = %+v, %v", page, err)
	}
	m := page.Items[0]
	if m.RevisionPresetID != nil || m.RuntimeVariantID == nil || m.RuntimeVariantID.UUID() != e.variant || m.ImageID == nil {
		t.Fatalf("model revision = %+v", m)
	}
	if len(m.PresetValues) != 1 || m.PresetValues[0].Value != "fast" || string(m.ModelDefinitionOverride) != `{"models": [{"service": {"port": 8001}}]}` {
		t.Fatalf("values = %+v, definition = %s", m.PresetValues, m.ModelDefinitionOverride)
	}
}

// The mount, the command and the environment take one path of the model folder.
func TestCreateModelMountsAnEmptyDestinationAtTheDefault(t *testing.T) {
	e := newEnv(t)
	in := e.modelInput(t)
	in.Revision.ModelMount.Destination = new("")
	got, err := e.store.CreateModel(e.admin, in, noFile())
	if err != nil {
		t.Fatal(err)
	}
	var path string
	const sql = `SELECT concat_ws(' ', r.environ::jsonb->>'BACKEND_MODEL_PATH', m.model_mount_destination)
		FROM deployment_revisions r JOIN model_revisions m ON m.deployment_revision_id = r.id WHERE r.deployment_id = $1`
	if err := e.pool.QueryRow(t.Context(), sql, got.ID.UUID()).Scan(&path); err != nil || path != "/models /models" {
		t.Fatalf("paths = %q, %v", path, err)
	}
}

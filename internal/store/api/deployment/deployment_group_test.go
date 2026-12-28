package deploymentstore_test

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	deploymentstore "github.com/lablup/backend.ai/internal/store/api/deployment"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// plainComponent is a deployment component with the ports given.
func (e *env) plainComponent(t *testing.T, name string, ports []int32, dependsOn ...string) deployment.DeploymentGroupComponentInput {
	t.Helper()
	image := e.image(t)
	rev := deployment.RevisionInput{ImageID: &image}
	for _, p := range ports {
		rev.Ports = append(rev.Ports, deployment.Port{Port: p, Protocol: deployment.PortHTTP})
	}
	return deployment.DeploymentGroupComponentInput{
		Name: name, Kind: deployment.ComponentDeployment, DependsOn: dependsOn,
		Create: deployment.CreateInput{
			ProjectID: entity.NewID[entity.ProjectKind](e.project), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](e.group),
			Name: name, Revision: rev,
		},
	}
}

func (e *env) modelComponent(t *testing.T, name string, dependsOn ...string) deployment.DeploymentGroupComponentInput {
	t.Helper()
	in := e.modelInput(t)
	in.Name = name
	return deployment.DeploymentGroupComponentInput{Name: name, Kind: deployment.ComponentModelDeployment, Create: in, DependsOn: dependsOn}
}

func (e *env) groupOf(t *testing.T, name string, components ...deployment.DeploymentGroupComponentInput) deployment.CreateDeploymentGroupInput {
	t.Helper()
	return deployment.CreateDeploymentGroupInput{ProjectID: entity.NewID[entity.ProjectKind](e.project), Name: name, Components: components}
}

func modelFiles(names ...string) map[string]deployment.ModelFile {
	out := map[string]deployment.ModelFile{}
	for _, n := range names {
		out[n] = noFile()
	}
	return out
}

func (e *env) createGroup(t *testing.T, in deployment.CreateDeploymentGroupInput, files map[string]deployment.ModelFile) deployment.DeploymentGroup {
	t.Helper()
	got, err := e.store.CreateDeploymentGroup(e.admin, in, files)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (e *env) setGroupState(t *testing.T, id deploymentgroup.DeploymentGroupID, state deployment.DeploymentGroupState) {
	t.Helper()
	e.exec(t, `UPDATE deployment_groups SET state = $2::text, terminated_at = CASE WHEN $2::text = 'terminated' THEN now() END WHERE id = $1`, id.UUID(), string(state))
}

// deployComponent stands for the worker: the component named gets the deployment dep.
func (e *env) deployComponent(t *testing.T, id deploymentgroup.DeploymentGroupID, name string, dep entity.DeploymentID) {
	t.Helper()
	e.exec(t, `UPDATE deployment_group_components SET deployment_id = $3, state = 'created' WHERE deployment_group_id = $1 AND name = $2`, id.UUID(), name, dep.UUID())
}

func (e *env) groupRows(t *testing.T) int {
	t.Helper()
	return e.count(t, `SELECT (SELECT count(*) FROM deployment_groups) + (SELECT count(*) FROM deployment_group_components)
		+ (SELECT count(*) FROM deployment_group_dependencies)`)
}

func TestCreateDeploymentGroupThatFailsLeavesNoRow(t *testing.T) {
	e := newEnv(t)
	noPort := e.groupOf(t, "svc", e.plainComponent(t, "db", nil), e.plainComponent(t, "api", []int32{8000}, "db"))
	_, err := e.store.CreateDeploymentGroup(e.admin, noPort, nil)
	wantKind(t, err, errcode.InvalidInput)

	// The second component is one its standalone creation refuses in the transaction.
	bad := e.plainComponent(t, "api", nil)
	missing := entity.NewID[entity.ImageKind](uuid.Must(uuid.NewV7()))
	bad.Create.Revision.ImageID = &missing
	_, err = e.store.CreateDeploymentGroup(e.admin, e.groupOf(t, "svc", e.plainComponent(t, "db", nil), bad), nil)
	wantKind(t, err, errcode.InvalidInput)
	gpu := e.plainComponent(t, "api", nil)
	gpu.Create.Revision.Slots = []deployment.SlotInput{{SlotName: session.SlotCudaDevice, Quantity: "1"}}
	_, err = e.store.CreateDeploymentGroup(e.admin, e.groupOf(t, "svc", gpu), nil)
	wantKind(t, err, errcode.InvalidInput)
	if n := e.groupRows(t); n != 0 {
		t.Fatalf("%d rows are left", n)
	}

	in := e.groupOf(t, "svc", e.plainComponent(t, "db", nil))
	e.createGroup(t, in, nil)
	_, err = e.store.CreateDeploymentGroup(e.admin, in, nil)
	wantKind(t, err, errcode.Conflict)
}

func TestCreateDeploymentGroup(t *testing.T) {
	e := newEnv(t)
	nodes := e.count(t, `SELECT count(*) FROM virtual_entities`)
	wakes := e.wake.n.Load()
	in := e.groupOf(t, "svc", e.plainComponent(t, "db", []int32{5432}), e.modelComponent(t, "model", "db"), e.plainComponent(t, "web", nil, "model", "db"))
	got := e.createGroup(t, in, modelFiles("model"))

	if got.State != deployment.DeploymentGroupCreating || got.DesiredState != deployment.DesiredReady ||
		got.DependencyTimeoutSeconds != deployment.DefaultDependencyTimeoutSeconds || got.OwnerID.UUID() != e.user {
		t.Fatalf("group = %+v", got)
	}
	var names []string
	for _, c := range got.Components {
		names = append(names, c.Name)
		if c.State != deployment.ComponentWaiting {
			t.Errorf("%s is %s", c.Name, c.State)
		}
	}
	if !slices.Equal(names, []string{"db", "model", "web"}) || !slices.Equal(got.Components[2].DependsOn, []string{"model", "db"}) {
		t.Fatalf("components = %+v", got.Components)
	}
	for _, table := range []string{"deployments", "model_deployments", "deployment_revisions", "model_revisions"} {
		if n := e.count(t, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("%s has %d rows", table, n)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities`); n != nodes+1 {
		t.Errorf("graph nodes = %d, want %d", n, nodes+1)
	}
	if n := e.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1`, got.ID.UUID()); n != 2 {
		t.Errorf("history rows = %d", n)
	}
	if e.wake.n.Load() != wakes+1 {
		t.Errorf("notifications = %d", e.wake.n.Load()-wakes)
	}
}

func (e *env) spec(t *testing.T, id deploymentgroup.DeploymentGroupID, name string) deployment.DeploymentGroupSpec {
	t.Helper()
	var raw []byte
	if err := e.pool.QueryRow(t.Context(), `SELECT spec FROM deployment_group_components WHERE deployment_group_id = $1 AND name = $2`, id.UUID(), name).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var out deployment.DeploymentGroupSpec
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// columns is a row by column name.
type columns = map[string]any

// rowsOf names the rows of table that belong to id by the column owner; ignored are the columns
// left out of them besides the ids and the times.
type rowsOf struct {
	table, owner string
	id           any
	ignored      []string
}

// wholeRows returns every column of the rows, without the ids and the
// times, so a column the standalone creation comes to write and the spec does not
// hold fails the comparison.
func (e *env) wholeRows(t *testing.T, of rowsOf) []any {
	t.Helper()
	skip := append([]string{"id", "created_at", "updated_at", of.owner}, of.ignored...)
	rows, err := e.pool.Query(t.Context(), `SELECT to_jsonb(r) - $2::text[] FROM `+of.table+` r WHERE `+of.owner+` = $1`, of.id, skip)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		t.Fatal(err)
	}
	items := make([]any, len(out))
	for i, raw := range out {
		if err := json.Unmarshal(raw, &items[i]); err != nil {
			t.Fatal(err)
		}
	}
	return items
}

// comparable drops what is empty, so that a null column and a field left out are the same, reads
// a number written as text and orders each list.
func comparable(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, item := range x {
			if c := comparable(item); c != nil {
				out[k] = c
			}
		}
		if len(out) > 0 {
			return out
		}
	case []any:
		var out []any
		for _, item := range x {
			out = append(out, comparable(item))
		}
		slices.SortFunc(out, func(a, b any) int {
			x, _ := json.Marshal(a)
			y, _ := json.Marshal(b)
			return bytes.Compare(x, y)
		})
		if len(out) > 0 {
			return out
		}
	case string:
		if n, err := strconv.ParseFloat(x, 64); err == nil {
			return n
		}
		return x
	default:
		return x
	}
	return nil
}

// same compares what the spec says the rows hold with the rows.
func same(t *testing.T, what string, spec, rows any) {
	t.Helper()
	normal := func(v any) (any, []byte) {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var out any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return comparable(out), raw
	}
	a, specJSON := normal(spec)
	b, rowJSON := normal(rows)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("%s: spec = %s\nrows = %s", what, specJSON, rowJSON)
	}
}

// revisionColumns are the columns a deployment revision and a model revision share.
func revisionColumns(r deployment.DeploymentGroupRevisionSpec) columns {
	m := r.ModelMount
	return columns{
		"image_id": r.ImageID, "cluster_mode": r.ClusterMode, "cluster_size": r.ClusterSize, "resource_opts": r.ResourceOpts,
		"environ": r.Environ, "runtime_variant_id": r.RuntimeVariantID, "revision_preset_id": r.RevisionPresetID,
		"model_vfolder_id": m.VFolderID, "model_mount_destination": m.Destination, "model_mount_subpath": m.Subpath,
		"model_mount_permission": m.Permission, "model_definition_path": m.DefinitionPath,
		"model_definition_override": r.ModelDefinitionOverride, "device_model_id": r.DeviceModelID,
	}
}

// revisionTables names the tables of the children of a revision row.
type revisionTables struct {
	prefix, owner, values string
	id                    uuid.UUID
}

// sameChildren compares the slots, mounts and preset values of a revision.
func (e *env) sameChildren(t *testing.T, r deployment.DeploymentGroupRevisionSpec, in revisionTables) {
	t.Helper()
	var slots, mounts, values []columns
	for _, s := range r.Slots {
		slots = append(slots, columns{"resource_slot_type_id": s.TypeID, "quantity": s.Quantity})
	}
	for _, m := range r.Mounts {
		mounts = append(mounts, columns{"vfolder_id": m.VFolderID, "mount_destination": m.Destination, "mount_permission": m.Permission, "subpath": m.Subpath})
	}
	for _, v := range r.PresetValues {
		values = append(values, columns{"runtime_variant_preset_id": v.RuntimeVariantPresetID, "preset_target": v.PresetTarget, "value_type": v.ValueType, "key": v.Key, "value": v.Value})
	}
	same(t, in.prefix+" slots", slots, e.wholeRows(t, rowsOf{table: in.prefix + "_resource_slots", owner: in.owner, id: in.id}))
	same(t, in.prefix+" mounts", mounts, e.wholeRows(t, rowsOf{table: in.prefix + "_mounts", owner: in.owner, id: in.id}))
	same(t, in.prefix+" preset values", values, e.wholeRows(t, rowsOf{table: in.values, owner: in.owner, id: in.id}))
}

func (e *env) sameAsRows(t *testing.T, spec deployment.DeploymentGroupSpec, id uuid.UUID) {
	t.Helper()
	d := spec.Deployment
	// The columns left out are the state of a running deployment and the defaults no creation
	// writes.
	same(t, "deployment", []columns{{
		"name": d.Name, "domain_id": d.DomainID, "project_id": d.ProjectID, "resource_group_id": d.ResourceGroupID,
		"creator_id": d.CreatorID, "owner_id": d.OwnerID, "tags": d.Tags, "replica_count": d.ReplicaCount,
		"open_to_public": d.OpenToPublic, "route_port": d.RoutePort, "strategy": d.Strategy, "strategy_settings": d.StrategySettings,
		"revision_history_limit": d.RevisionHistoryLimit, "managed_by": d.ManagedBy,
	}}, e.wholeRows(t, rowsOf{table: "deployments", owner: "id", id: id, ignored: []string{"desired_state", "state", "state_changed_at",
		"primary_replica_group_id", "target_revision_id", "deploying_timeout_seconds", "agent_selection_policy"}}))
	var agents []columns
	for _, a := range d.AgentIDs {
		agents = append(agents, columns{"agent_id": a})
	}
	same(t, "agents", agents, e.wholeRows(t, rowsOf{table: "agent_deployment_relations", owner: "deployment_id", id: id}))

	r := spec.Revision
	want := revisionColumns(r)
	want["resource_group_id"], want["startup_command"], want["bootstrap_script"] = d.ResourceGroupID, r.StartupCommand, r.BootstrapScript
	want["callback_url"], want["termination_grace_period"] = r.CallbackURL, r.TerminationGracePeriod
	if h := r.HealthCheck; h != nil {
		want["health_check_port"], want["health_check_path"], want["health_check_interval"] = h.Port, h.Path, h.Interval
		want["health_check_max_retries"], want["health_check_initial_delay"] = h.MaxRetries, h.InitialDelay
		want["health_check_max_wait_time"], want["health_check_expected_status_code"] = h.MaxWaitTime, h.ExpectedStatusCode
	}
	if m := r.MetricsEndpoint; m != nil {
		want["metrics_port"], want["metrics_path"] = m.Port, m.Path
	}
	// The spec holds no device count. Compare it with that of the spec once it holds one.
	want["cuda_devices"] = 0
	same(t, "revision", []columns{want}, e.wholeRows(t, rowsOf{table: "deployment_revisions", owner: "deployment_id", id: id, ignored: []string{"revision_number"}}))
	revision := e.scan(t, `SELECT id FROM deployment_revisions WHERE deployment_id = $1`, id)
	e.sameChildren(t, r, revisionTables{prefix: "deployment_revision", owner: "deployment_revision_id",
		values: "deployment_revision_runtime_variant_preset_values", id: revision})
	var ports []columns
	for i, p := range r.Ports {
		ports = append(ports, columns{"position": i, "port": p.Port, "protocol": p.Protocol})
	}
	same(t, "ports", ports, e.wholeRows(t, rowsOf{table: "deployment_revision_ports", owner: "deployment_revision_id", id: revision}))

	if m := spec.ModelRevision; m != nil {
		same(t, "model revision", []columns{revisionColumns(*m)},
			e.wholeRows(t, rowsOf{table: "model_revisions", owner: "model_deployment_id", id: id,
				ignored: []string{"revision_number", "deployment_revision_id"}}))
		model := e.scan(t, `SELECT id FROM model_revisions WHERE model_deployment_id = $1`, id)
		e.sameChildren(t, *m, revisionTables{prefix: "model_revision", owner: "model_revision_id", values: "model_revision_preset_values", id: model})
	}
}

// specInputs are a model component and a deployment component of which every value differs from
// its default.
func (e *env) specInputs(t *testing.T) (deployment.DeploymentGroupComponentInput, deployment.DeploymentGroupComponentInput) {
	t.Helper()
	count, limit, port, strategy := int32(3), int32(4), int32(8000), deployment.StrategyBlueGreen
	callback, startup, bootstrap, destination, subpath := "https://example.com/done", "sleep 1", "echo ready", "/data", "sub"
	slot := "test.slot" + suffix()
	e.exec(t, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count')`, slot)
	agent := entity.NewID[entity.AgentKind](e.scan(t, `INSERT INTO agents (name, resource_group_id, version, architecture)
		VALUES ($1, $2, '1', 'x86_64') RETURNING id`, "a"+suffix(), e.group))
	slots := []deployment.SlotInput{{SlotName: slot, Quantity: "1.5"}, e.gpuSlot(t)}
	device := e.deviceModel(t, agent.UUID())

	model := e.modelComponent(t, "model")
	open, permission, definition, modelSubpath := true, "ro", "conf/model.yaml", "weights"
	mount := model.Create.Revision.ModelMount
	mount.Permission, mount.DefinitionPath, mount.Subpath = &permission, &definition, &modelSubpath
	model.Create.OpenToPublic = &open
	preset := e.scan(t, `INSERT INTO deployment_revision_presets (runtime_variant_id, name, rank, image_id, resource_opts, environ)
		VALUES ($1, 'spec', 1, $2, '{"shmem":"1g"}', '{"FROM_PRESET":"yes"}') RETURNING id`, e.variant, model.Create.Revision.ImageID.UUID())
	presetID := entity.NewID[entity.DeploymentPresetKind](preset)
	extra := []deployment.MountInput{{VFolderID: e.modelFolder(t), Destination: &destination, Subpath: &subpath}}
	in := &model.Create
	in.ReplicaCount, in.RevisionHistoryLimit, in.RoutePort, in.Strategy = &count, &limit, &port, &strategy
	in.StrategySettings = json.RawMessage(`{"auto_promote":true,"promote_delay_seconds":30}`)
	in.Tags, in.AgentIDs = []string{"a", "b"}, []entity.AgentID{agent}
	in.Revision.PresetID, in.Revision.Slots, in.Revision.Mounts = &presetID, slots, extra
	in.Revision.Environ = json.RawMessage(`{"KEY":"value"}`)
	in.Revision.CallbackURL, in.Revision.DeviceModelID = &callback, &device
	in.Revision.PresetValues = []deployment.PresetValueInput{{RuntimeVariantPresetID: e.preset(t, "env", "TUNE"), Value: "1x"}}

	plain := e.plainComponent(t, "web", []int32{8000, 8001})
	chosen := int32(8001)
	in = &plain.Create
	in.OpenToPublic = &open
	in.ReplicaCount, in.RevisionHistoryLimit, in.RoutePort, in.Strategy = &count, &limit, &chosen, &strategy
	in.StrategySettings, in.AgentIDs = json.RawMessage(`{"auto_promote":true}`), []entity.AgentID{agent}
	// A deployment converts cuda.device and a component stores it as given, so the deployment
	// component asks in cuda.mem, which neither converts.
	in.Revision.Slots = []deployment.SlotInput{slots[0], {SlotName: session.SlotCudaMem, Quantity: "1"}}
	in.Revision.Mounts, in.Revision.DeviceModelID = extra, &device
	in.Revision.HealthCheck = &deployment.HealthCheckInput{Port: 8001}
	in.Revision.StartupCommand, in.Revision.BootstrapScript = &startup, &bootstrap

	return model, plain
}

// definitionFile is the model definition file the model component of specInputs names.
func definitionFile() map[string]deployment.ModelFile {
	return map[string]deployment.ModelFile{"model": {Asked: true, Definition: json.RawMessage(`{"models":[{"service":{"port":8000,"start_command":"serve"}}]}`)}}
}

// The stored values of a component are the ones the rows of the standalone creation of the same
// input hold. Every value of the input differs from its default.
func TestDeploymentGroupSpecHoldsWhatTheStandaloneCreationWrites(t *testing.T) {
	e := newEnv(t)
	model, plain := e.specInputs(t)

	group := e.createGroup(t, e.groupOf(t, "svc", model, plain), definitionFile())
	served, err := e.store.CreateModel(e.admin, model.Create, definitionFile()["model"])
	if err != nil {
		t.Fatal(err)
	}
	web, err := e.store.Create(e.admin, plain.Create, deployment.ModelFile{})
	if err != nil {
		t.Fatal(err)
	}

	got := e.spec(t, group.ID, "model")
	if got.Version != deployment.DeploymentGroupSpecVersion || got.ModelRevision == nil || len(got.Revision.Slots) != 2 || len(got.ModelRevision.PresetValues) == 0 {
		t.Fatalf("spec = %+v", got)
	}
	// The served name of the deployment of a component is the id it will have.
	id := entity.DeploymentID{}
	if err := e.pool.QueryRow(t.Context(), `SELECT deployment_id FROM deployment_group_components WHERE deployment_group_id = $1 AND name = 'model'`, group.ID.UUID()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	replaced, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	got = deployment.DeploymentGroupSpec{}
	if err := json.Unmarshal(bytes.ReplaceAll(replaced, []byte(id.String()), []byte(served.ID.String())), &got); err != nil {
		t.Fatal(err)
	}
	e.sameAsRows(t, got, served.ID.UUID())

	got = e.spec(t, group.ID, "web")
	if got.ModelRevision != nil {
		t.Fatalf("spec = %+v", got)
	}
	e.sameAsRows(t, got, web.ID.UUID())
}

type recordedAudit struct{ entries []audit.Entry }

func (r *recordedAudit) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	r.entries = append(r.entries, e)
	return nil
}

// audited is the store of the env with its audit entries kept.
func (e *env) audited(t *testing.T) (*deploymentstore.Store, *recordedAudit) {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	records := &recordedAudit{}
	store, err := deploymentstore.New(deploymentstore.Deps{
		Pools: db.NewPools(e.pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: records,
		History: history.New(), Positions: writepos.New(), Wakeup: e.wake, Graph: graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, records
}

func (r *recordedAudit) refused(t *testing.T, err error) {
	t.Helper()
	wantKind(t, err, errcode.Forbidden)
	if len(r.entries) == 0 || r.entries[len(r.entries)-1].Result != audit.Refused {
		t.Fatalf("audit entries = %+v", r.entries)
	}
	r.entries = nil
}

func TestDeploymentGroupPermissions(t *testing.T) {
	e := newEnv(t)
	store, records := e.audited(t)
	project := entity.NewID[entity.ProjectKind](e.project).Runtime()
	model := e.modelComponent(t, "model")
	plain := e.plainComponent(t, "web", []int32{8000})
	in := e.groupOf(t, "svc", model, plain)
	e.provisionIn(t, model.Create.Revision.ImageID.Runtime(), project)
	e.provisionIn(t, plain.Create.Revision.ImageID.Runtime(), project)
	e.provisionIn(t, model.Create.Revision.ModelMount.VFolderID.Runtime(), project)

	groupType, imageType, folderType, modelType := deploymentgroup.Kind{}.Type(), entity.ImageKind{}.Type(), entity.VFolderKind{}.Type(), modeldeployment.Kind{}.Type()
	all := map[entity.Type]rbac.Permission{
		groupType: rbac.PermissionCreate, deployment.Type(): rbac.PermissionCreate, modelType: rbac.PermissionCreate,
		imageType: rbac.PermissionRead, folderType: rbac.PermissionRead,
	}
	without := func(typ entity.Type) context.Context {
		grants := map[entity.Type]rbac.Permission{}
		for k, v := range all {
			if k != typ {
				grants[k] = v
			}
		}
		return e.grantedUser(t, grants)
	}
	for typ := range all {
		_, err := store.CreateDeploymentGroup(without(typ), in, modelFiles("model"))
		records.refused(t, err)
	}
	if n := e.groupRows(t); n != 0 {
		t.Fatalf("%d rows are left", n)
	}
	group, err := store.CreateDeploymentGroup(e.grantedUser(t, all), in, modelFiles("model"))
	if err != nil {
		t.Fatal(err)
	}

	// The add and the removal need the UPDATE of the group and the permission of the component.
	e.setGroupState(t, group.ID, deployment.DeploymentGroupReady)
	added := e.plainComponent(t, "more", nil)
	e.provisionIn(t, added.Create.Revision.ImageID.Runtime(), project)
	addIn := deployment.AddDeploymentGroupComponentInput{GroupID: group.ID, Component: added}
	all[groupType] = rbac.PermissionUpdate
	for _, typ := range []entity.Type{groupType, deployment.Type(), imageType} {
		_, err := store.AddDeploymentGroupComponent(without(typ), addIn, deployment.ModelFile{})
		records.refused(t, err)
	}
	if _, err := store.AddDeploymentGroupComponent(e.grantedUser(t, all), addIn, deployment.ModelFile{}); err != nil {
		t.Fatal(err)
	}

	removeIn := deployment.RemoveDeploymentGroupComponentInput{GroupID: group.ID, Name: "more"}
	all[deployment.Type()] = rbac.PermissionSoftDelete
	for _, typ := range []entity.Type{groupType, deployment.Type()} {
		_, err := store.RemoveDeploymentGroupComponent(without(typ), removeIn)
		records.refused(t, err)
	}
	if _, err := store.RemoveDeploymentGroupComponent(e.grantedUser(t, all), removeIn); err != nil {
		t.Fatal(err)
	}
}

func TestReadAndSearchDeploymentGroups(t *testing.T) {
	e := newEnv(t)
	group := e.createGroup(t, e.groupOf(t, "svc", e.plainComponent(t, "db", []int32{5432}), e.plainComponent(t, "web", nil, "db")), nil)
	reader := e.grantedUser(t, map[entity.Type]rbac.Permission{deploymentgroup.Kind{}.Type(): rbac.PermissionRead})
	other := e.grantedUser(t, map[entity.Type]rbac.Permission{deployment.Type(): rbac.PermissionRead})

	got, err := e.store.GetDeploymentGroup(reader, group.ID)
	if err != nil || !reflect.DeepEqual(got.Components, group.Components) {
		t.Fatalf("group = %+v, %v", got, err)
	}
	_, err = e.store.GetDeploymentGroup(other, group.ID)
	wantKind(t, err, errcode.Forbidden)
	bulk, err := e.store.BulkGetDeploymentGroup(other, []deploymentgroup.DeploymentGroupID{group.ID})
	if err != nil || len(bulk.Successes) != 0 || len(bulk.Failed) != 1 {
		t.Fatalf("bulk = %+v, %v", bulk, err)
	}

	scope := deployment.Scope{Projects: []entity.ProjectID{group.ProjectID}}
	_, err = e.store.ScopedSearchDeploymentGroups(other, scope, deployment.DeploymentGroupSearchInput{})
	wantKind(t, err, errcode.Forbidden)
	_, err = e.store.GlobalSearchDeploymentGroups(reader, deployment.DeploymentGroupSearchInput{})
	wantKind(t, err, errcode.Forbidden)
	for name, c := range map[string]struct {
		ctx   context.Context
		scope deployment.Scope
	}{
		"project": {reader, scope},
		"domain":  {e.admin, deployment.Scope{Domains: []entity.DomainID{entity.NewID[entity.DomainKind](e.domain)}}},
		"owner":   {e.admin, deployment.Scope{Users: []entity.UserID{group.OwnerID}}},
	} {
		res, err := e.store.ScopedSearchDeploymentGroups(c.ctx, c.scope, deployment.DeploymentGroupSearchInput{})
		if err != nil || len(res.Items) != 1 || !reflect.DeepEqual(res.Items[0].Components, group.Components) {
			t.Errorf("%s search = %+v, %v", name, res, err)
		}
	}
	if res, err := e.store.MySearchDeploymentGroups(e.admin, deployment.DeploymentGroupSearchInput{}); err != nil || len(res.Items) != 1 {
		t.Errorf("my search = %+v, %v", res, err)
	}
	name := "none"
	filtered, err := e.store.GlobalSearchDeploymentGroups(e.admin, deployment.DeploymentGroupSearchInput{
		Filter: deployment.DeploymentGroupFilter{Name: &query.StringFilter{Equals: &name}},
	})
	if err != nil || len(filtered.Items) != 0 {
		t.Errorf("filtered = %+v, %v", filtered, err)
	}
}

func TestTerminateAndPurgeADeploymentGroup(t *testing.T) {
	e := newEnv(t)
	group := e.createGroup(t, e.groupOf(t, "svc", e.plainComponent(t, "db", []int32{5432}), e.plainComponent(t, "web", nil, "db")), nil)
	dep := e.insert(t, fixture{name: "db"})
	e.provision(t, dep.Runtime())
	e.deployComponent(t, group.ID, "db", dep)

	// The component is ended and purged through its group only.
	_, err := e.store.Terminate(e.admin, dep, deployment.TerminateInput{})
	wantKind(t, err, errcode.Conflict)
	res, err := e.store.PartialBulkTerminate(e.admin, deployment.BulkTerminateInput{IDs: []entity.DeploymentID{dep}})
	if err != nil || len(res.Failed) != 1 {
		t.Fatalf("bulk = %+v, %v", res, err)
	}

	noComponent := e.grantedUser(t, map[entity.Type]rbac.Permission{deploymentgroup.Kind{}.Type(): rbac.PermissionSoftDelete})
	_, err = e.store.TerminateDeploymentGroup(noComponent, group.ID)
	wantKind(t, err, errcode.Forbidden)
	_, err = e.store.PurgeDeploymentGroup(e.admin, group.ID)
	wantKind(t, err, errcode.Conflict)

	wakes := e.wake.n.Load()
	for range 2 {
		got, err := e.store.TerminateDeploymentGroup(e.admin, group.ID)
		if err != nil || got.DesiredState != deployment.DesiredTerminated {
			t.Fatalf("group = %+v, %v", got, err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM transition_history WHERE target_id = $1`, group.ID.UUID()); n != 3 {
		t.Errorf("history rows = %d", n)
	}
	if e.wake.n.Load() != wakes+1 {
		t.Errorf("notifications = %d", e.wake.n.Load()-wakes)
	}
	bulk, err := e.store.PartialBulkTerminateDeploymentGroup(e.admin, []deploymentgroup.DeploymentGroupID{group.ID})
	if err != nil || len(bulk.Successes) != 1 {
		t.Fatalf("bulk = %+v, %v", bulk, err)
	}

	e.setGroupState(t, group.ID, deployment.DeploymentGroupTerminated)
	if _, err := e.store.Terminate(e.admin, dep, deployment.TerminateInput{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.PurgeDeploymentGroup(e.admin, group.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.groupRows(t); n != 0 {
		t.Errorf("%d rows are left", n)
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_id = $1`, group.ID.UUID()); n != 0 {
		t.Errorf("graph nodes = %d", n)
	}
	if n := e.count(t, `SELECT count(*) FROM deployments WHERE id = $1`, dep.UUID()); n != 1 {
		t.Errorf("the deployment of the component is gone")
	}
}

func TestAddAndRemoveDeploymentGroupComponents(t *testing.T) {
	e := newEnv(t)
	group := e.createGroup(t, e.groupOf(t, "svc", e.plainComponent(t, "db", []int32{5432}), e.plainComponent(t, "web", nil, "db")), nil)
	add := func(name string, ports []int32, dependsOn ...string) error {
		_, err := e.store.AddDeploymentGroupComponent(e.admin,
			deployment.AddDeploymentGroupComponentInput{GroupID: group.ID, Component: e.plainComponent(t, name, ports, dependsOn...)}, deployment.ModelFile{})
		return err
	}
	remove := func(name string) error {
		_, err := e.store.RemoveDeploymentGroupComponent(e.admin, deployment.RemoveDeploymentGroupComponentInput{GroupID: group.ID, Name: name})
		return err
	}

	for _, state := range []deployment.DeploymentGroupState{
		deployment.DeploymentGroupCreating, deployment.DeploymentGroupFailed, deployment.DeploymentGroupTerminating, deployment.DeploymentGroupTerminated,
	} {
		e.setGroupState(t, group.ID, state)
		wantKind(t, add("cache", nil), errcode.Conflict)
		if state != deployment.DeploymentGroupCreating {
			wantKind(t, remove("web"), errcode.Conflict)
		}
	}
	e.setGroupState(t, group.ID, deployment.DeploymentGroupReady)
	wantKind(t, add("db", nil), errcode.InvalidInput)
	wantKind(t, add("cache", nil, "none"), errcode.InvalidInput)
	wantKind(t, add("cache", nil, "web"), errcode.InvalidInput)
	if err := add("cache", nil, "db"); err != nil {
		t.Fatal(err)
	}
	wantKind(t, remove("db"), errcode.Conflict)
	wantKind(t, remove("none"), errcode.NotFound)

	// With no deployment the row is deleted, with one the component becomes terminating.
	if err := remove("cache"); err != nil {
		t.Fatal(err)
	}
	dep := e.insert(t, fixture{name: "web"})
	e.provision(t, dep.Runtime())
	e.deployComponent(t, group.ID, "web", dep)
	if err := remove("web"); err != nil {
		t.Fatal(err)
	}
	if err := remove("web"); err != nil {
		t.Fatal(err)
	}
	got, err := e.store.GetDeploymentGroup(e.admin, group.ID)
	if err != nil || len(got.Components) != 2 || got.Components[1].State != deployment.ComponentTerminating {
		t.Fatalf("group = %+v, %v", got, err)
	}
}

func TestAModelDeploymentAndATokenOfADeploymentGroup(t *testing.T) {
	e := newEnv(t)
	served := e.servedModel(t)
	group := e.createGroup(t, e.groupOf(t, "svc", e.modelComponent(t, "model")), modelFiles("model"))
	e.deployComponent(t, group.ID, "model", served.dep)

	_, err := e.store.TerminateModel(e.admin, served.id, deployment.TerminateInput{})
	wantKind(t, err, errcode.Conflict)
	bulk, err := e.store.PartialBulkTerminateModel(e.admin, deployment.BulkTerminateModelInput{IDs: []modeldeployment.ModelDeploymentID{served.id}})
	if err != nil || len(bulk.Failed) != 1 {
		t.Fatalf("bulk = %+v, %v", bulk, err)
	}
	e.exec(t, `UPDATE deployments SET desired_state = 'terminated', state = 'terminated', terminated_at = now() WHERE id = $1`, served.dep.UUID())
	_, err = e.store.PurgeModel(e.admin, served.id)
	wantKind(t, err, errcode.Conflict)

	token := e.scan(t, `INSERT INTO deployment_access_tokens (deployment_id, token_hash, deployment_group_id)
		VALUES ($1, sha256($2), $3) RETURNING id`, served.dep.UUID(), []byte(suffix()), group.ID.UUID())
	id := entity.NewFieldID[deployment.AccessTokenKind](token)
	_, err = e.store.PurgeToken(e.admin, id)
	wantKind(t, err, errcode.Conflict)
	tokens, err := e.store.PartialBulkPurgeToken(e.admin, []deployment.AccessTokenID{id})
	if err != nil || len(tokens.Failed) != 1 {
		t.Fatalf("tokens = %+v, %v", tokens, err)
	}

	e.setGroupState(t, group.ID, deployment.DeploymentGroupTerminated)
	if _, err := e.store.PurgeModel(e.admin, served.id); err != nil {
		t.Fatal(err)
	}
}

// The ports of a dependency are the ones of the active revisions of its deployment, and of the
// stored values while it has none.
func TestADependencyOnADeployedComponentTakesThePortsOfItsActiveRevisions(t *testing.T) {
	e := newEnv(t)
	group := e.createGroup(t, e.groupOf(t, "svc", e.plainComponent(t, "db", []int32{5432})), nil)
	e.setGroupState(t, group.ID, deployment.DeploymentGroupReady)
	dep := e.insert(t, fixture{name: "db"})
	revision := e.revision(t, dep, 1)
	e.exec(t, `UPDATE deployments SET target_revision_id = $2 WHERE id = $1`, dep.UUID(), revision)
	// A revision with no model and no ports takes no dependency.
	e.exec(t, `UPDATE deployment_revisions SET runtime_variant_id = NULL WHERE id = $1`, revision)
	e.deployComponent(t, group.ID, "db", dep)
	add := func(name string) error {
		in := deployment.AddDeploymentGroupComponentInput{GroupID: group.ID, Component: e.plainComponent(t, name, nil, "db")}
		_, err := e.store.AddDeploymentGroupComponent(e.admin, in, deployment.ModelFile{})
		return err
	}
	wantKind(t, add("first"), errcode.InvalidInput)
	e.exec(t, `INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol) VALUES ($1, 0, 8000, 'http')`, revision)
	if err := add("second"); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `DELETE FROM deployment_revision_ports WHERE deployment_revision_id = $1`, revision)
	e.exec(t, `UPDATE deployment_revisions SET runtime_variant_id = $2 WHERE id = $1`, revision, e.variant)
	if err := add("third"); err != nil {
		t.Fatalf("a revision whose ports are not filled yet: %v", err)
	}
}

func TestTerminationOfAGroupNeedsTheSoftDeleteOfTheKindsWithNoDeployment(t *testing.T) {
	e := newEnv(t)
	group := e.createGroup(t, e.groupOf(t, "svc", e.plainComponent(t, "db", nil), e.modelComponent(t, "model")), modelFiles("model"))
	all := map[entity.Type]rbac.Permission{
		deploymentgroup.Kind{}.Type(): rbac.PermissionSoftDelete, deployment.Type(): rbac.PermissionSoftDelete,
		modeldeployment.Kind{}.Type(): rbac.PermissionSoftDelete,
	}
	for _, typ := range []entity.Type{deployment.Type(), modeldeployment.Kind{}.Type()} {
		grants := maps.Clone(all)
		delete(grants, typ)
		_, err := e.store.TerminateDeploymentGroup(e.grantedUser(t, grants), group.ID)
		wantKind(t, err, errcode.Forbidden)
	}
	if _, err := e.store.TerminateDeploymentGroup(e.grantedUser(t, all), group.ID); err != nil {
		t.Fatal(err)
	}
}

func TestTheSettledEnvironOfAComponentSetsNoNameOfAGroup(t *testing.T) {
	e := newEnv(t)
	fromPreset := e.modelComponent(t, "model")
	preset := e.scan(t, `INSERT INTO deployment_revision_presets (runtime_variant_id, name, rank, image_id, resource_opts, environ)
		VALUES ($1, 'env', 1, $2, '{}', '{"BACKENDAI_COMPONENT_DB_URL":"x"}') RETURNING id`, e.variant, fromPreset.Create.Revision.ImageID.UUID())
	id := entity.NewID[entity.DeploymentPresetKind](preset)
	fromPreset.Create.Revision.PresetID = &id
	fromValue := e.modelComponent(t, "model")
	fromValue.Create.Revision.PresetValues = []deployment.PresetValueInput{{RuntimeVariantPresetID: e.preset(t, "env", "BACKENDAI_COMPONENT_DB_URL"), Value: "x"}}
	for name, c := range map[string]deployment.DeploymentGroupComponentInput{"preset": fromPreset, "preset value": fromValue} {
		_, err := e.store.CreateDeploymentGroup(e.admin, e.groupOf(t, "svc", c), modelFiles("model"))
		if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want invalid input", name, err)
		}
	}
	if n := e.groupRows(t); n != 0 {
		t.Fatalf("%d rows are left", n)
	}
}

package deploymentstore_test

import (
	"context"
	"encoding/json"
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
	e.exec(t, `UPDATE deployment_groups SET state = $2, terminated_at = CASE WHEN $2 = 'terminated' THEN now() END WHERE id = $1`, id.UUID(), string(state))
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

const deploymentAsSpec = `SELECT jsonb_build_object('Name', name, 'DomainID', domain_id, 'ProjectID', project_id,
	'ResourceGroupID', resource_group_id, 'CreatorID', creator_id, 'OwnerID', owner_id, 'Tags', tags, 'ReplicaCount', replica_count,
	'OpenToPublic', open_to_public, 'RoutePort', route_port, 'Strategy', strategy, 'StrategySettings', strategy_settings,
	'RevisionHistoryLimit', revision_history_limit, 'ManagedBy', managed_by,
	'AgentIDs', (SELECT jsonb_agg(a.agent_id) FROM deployment_agents a WHERE a.deployment_id = d.id))
	FROM deployments d WHERE id = $1`

const revisionAsSpec = `SELECT jsonb_build_object('ImageID', image_id, 'ClusterMode', cluster_mode, 'ClusterSize', cluster_size,
	'ResourceOpts', resource_opts, 'Environ', environ, 'RuntimeVariantID', runtime_variant_id, 'RevisionPresetID', revision_preset_id,
	'ModelMount', jsonb_build_object('VFolderID', model_vfolder_id, 'Destination', model_mount_destination,
		'Subpath', model_mount_subpath, 'Permission', model_mount_permission, 'DefinitionPath', model_definition_path),
	'ModelDefinitionOverride', model_definition_override, 'StartupCommand', startup_command, 'BootstrapScript', bootstrap_script,
	'CallbackURL', callback_url, 'TerminationGracePeriod', termination_grace_period,
	'Mounts', (SELECT jsonb_agg(jsonb_build_object('VFolderID', m.vfolder_id, 'Destination', m.mount_destination,
		'Permission', m.mount_permission, 'Subpath', m.subpath)) FROM deployment_revision_mounts m WHERE m.deployment_revision_id = r.id),
	'PresetValues', (SELECT jsonb_agg(jsonb_build_object('RuntimeVariantPresetID', v.runtime_variant_preset_id, 'PresetTarget', v.preset_target,
		'ValueType', v.value_type, 'Key', v.key, 'Value', v.value)) FROM deployment_revision_runtime_variant_preset_values v WHERE v.deployment_revision_id = r.id),
	'Ports', (SELECT jsonb_agg(jsonb_build_object('Port', p.port, 'Protocol', p.protocol) ORDER BY p.position) FROM deployment_revision_ports p WHERE p.deployment_revision_id = r.id),
	'HealthCheck', CASE WHEN health_check_port IS NOT NULL THEN jsonb_build_object('Port', health_check_port, 'Path', health_check_path,
		'Interval', health_check_interval, 'MaxRetries', health_check_max_retries, 'InitialDelay', health_check_initial_delay,
		'MaxWaitTime', health_check_max_wait_time, 'ExpectedStatusCode', health_check_expected_status_code) END,
	'MetricsEndpoint', CASE WHEN metrics_port IS NOT NULL THEN jsonb_build_object('Port', metrics_port, 'Path', metrics_path) END)
	FROM deployment_revisions r WHERE deployment_id = $1`

const modelRevisionAsSpec = `SELECT jsonb_build_object('ImageID', image_id, 'ClusterMode', cluster_mode, 'ClusterSize', cluster_size,
	'ResourceOpts', resource_opts, 'Environ', environ, 'RuntimeVariantID', runtime_variant_id, 'RevisionPresetID', revision_preset_id,
	'ModelMount', jsonb_build_object('VFolderID', model_vfolder_id, 'Destination', model_mount_destination,
		'Subpath', model_mount_subpath, 'Permission', model_mount_permission, 'DefinitionPath', model_definition_path),
	'ModelDefinitionOverride', model_definition_override,
	'Mounts', (SELECT jsonb_agg(jsonb_build_object('VFolderID', m.vfolder_id, 'Destination', m.mount_destination,
		'Permission', m.mount_permission, 'Subpath', m.subpath)) FROM model_revision_mounts m WHERE m.model_revision_id = r.id),
	'PresetValues', (SELECT jsonb_agg(jsonb_build_object('RuntimeVariantPresetID', v.runtime_variant_preset_id, 'PresetTarget', v.preset_target,
		'ValueType', v.value_type, 'Key', v.key, 'Value', v.value)) FROM model_revision_preset_values v WHERE v.model_revision_id = r.id))
	FROM model_revisions r WHERE model_deployment_id = $1`

// comparable drops what is empty, so that a null column and a field left out are the same.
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

func (e *env) sameAsRow(t *testing.T, got any, sql string, id uuid.UUID) {
	t.Helper()
	var row []byte
	if err := e.pool.QueryRow(t.Context(), sql, id).Scan(&row); err != nil {
		t.Fatal(err)
	}
	spec, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if err := json.Unmarshal(spec, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(row, &b); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(comparable(a), comparable(b)) {
		t.Errorf("spec = %s\nrow  = %s", spec, row)
	}
}

// The stored values of a component are the ones the rows of the standalone creation of the same
// input hold.
func TestDeploymentGroupSpecHoldsWhatTheStandaloneCreationWrites(t *testing.T) {
	e := newEnv(t)
	count, callback := int32(3), "https://example.com/done"
	model := e.modelComponent(t, "model")
	model.Create.ReplicaCount = &count
	model.Create.Tags = []string{"a", "b"}
	model.Create.Revision.Environ = json.RawMessage(`{"KEY":"value"}`)
	model.Create.Revision.CallbackURL = &callback
	model.Create.Revision.PresetValues = []deployment.PresetValueInput{{RuntimeVariantPresetID: e.preset(t, "env", "TUNE"), Value: "1x"}}
	plain := e.plainComponent(t, "web", []int32{8000, 8001})
	plain.Create.Revision.HealthCheck = &deployment.HealthCheckInput{}
	extra := e.modelFolder(t)
	destination := "/data"
	plain.Create.Revision.Mounts = []deployment.MountInput{{VFolderID: extra, Destination: &destination}}

	group := e.createGroup(t, e.groupOf(t, "svc", model, plain), modelFiles("model"))
	served, err := e.store.CreateModel(e.admin, model.Create, noFile())
	if err != nil {
		t.Fatal(err)
	}
	web, err := e.store.Create(e.admin, plain.Create)
	if err != nil {
		t.Fatal(err)
	}

	got := e.spec(t, group.ID, "model")
	if got.Version != deployment.DeploymentGroupSpecVersion || got.ModelRevision == nil {
		t.Fatalf("spec = %+v", got)
	}
	e.sameAsRow(t, got.Deployment, deploymentAsSpec, served.ID.UUID())
	e.sameAsRow(t, got.Revision, revisionAsSpec, served.ID.UUID())
	e.sameAsRow(t, got.ModelRevision, modelRevisionAsSpec, served.ID.UUID())

	got = e.spec(t, group.ID, "web")
	if got.ModelRevision != nil {
		t.Fatalf("spec = %+v", got)
	}
	e.sameAsRow(t, got.Deployment, deploymentAsSpec, web.ID.UUID())
	e.sameAsRow(t, got.Revision, revisionAsSpec, web.ID.UUID())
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

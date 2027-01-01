package app_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
	ingressentity "github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

const environOfARequest = "environ-value-of-a-request"

// writer gives the user "writer" the permissions of the writes of groups in the project.
func (f *deploymentGroupFixture) writer() {
	f.t.Helper()
	grants := []seed.Grant{{On: entity.ImageKind{}.Type(), Perm: rbac.PermissionRead}}
	for _, on := range []entity.Type{deploymentgroup.Kind{}.Type(), entity.DeploymentKind{}.Type(), ingressentity.Kind{}.Type()} {
		for _, perm := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionCreate, rbac.PermissionUpdate, rbac.PermissionSoftDelete, rbac.PermissionHardDelete} {
			grants = append(grants, seed.Grant{On: on, Perm: perm})
		}
	}
	seed.NewRole(f.t, f.rows.pool, seed.Role{Scope: f.project.Runtime(), Users: []entity.UserID{f.users["writer"]}, Grants: grants})
}

// image inserts an image the project reaches.
func (f *deploymentGroupFixture) image() string {
	f.t.Helper()
	id := f.world.Image(f.t)
	err := pgx.BeginFunc(f.t.Context(), f.rows.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(f.t.Context(), tx, id.Runtime(), []entity.RuntimeID{f.project.Runtime()})
	})
	require.NoError(f.t, err)
	return id.String()
}

// groupComponent is a component of a request in the names of REST, or of GraphQL with camel.
type groupComponent struct {
	name      string
	camel     bool
	dependsOn []any
	// frontends is left out when nil.
	frontends []any
	environ   map[string]any
	ports     bool
}

func (f *deploymentGroupFixture) component(c groupComponent) map[string]any {
	f.t.Helper()
	key := func(rest, gql string) string {
		if c.camel {
			return gql
		}
		return rest
	}
	protocol := "http"
	if c.camel {
		protocol = "HTTP"
	}
	environ := c.environ
	if environ == nil {
		environ = map[string]any{"PLAIN": environOfARequest}
	}
	revision := map[string]any{key("image_id", "imageId"): f.image(), "environ": environ}
	if c.ports {
		revision["ports"] = []any{map[string]any{"port": 8000, "protocol": protocol}}
	}
	out := map[string]any{"name": c.name, "deployment": map[string]any{
		key("resource_group_id", "resourceGroupId"): f.world.Group.String(), "name": "of-" + c.name, key("initial_revision", "initialRevision"): revision,
	}}
	if c.dependsOn != nil {
		out[key("depends_on", "dependsOn")] = c.dependsOn
	}
	if c.frontends != nil {
		out[key("ingress_frontends", "ingressFrontends")] = c.frontends
	}
	return out
}

func (f *deploymentGroupFixture) body(v any) string {
	f.t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(f.t, err)
	return string(raw)
}

func (f *deploymentGroupFixture) createBody(name string, components ...map[string]any) string {
	return f.body(map[string]any{"project_id": f.project.String(), "name": name, "components": components})
}

func (f *deploymentGroupFixture) createInput(name string, components ...map[string]any) map[string]any {
	return map[string]any{"input": map[string]any{"projectId": f.project.String(), "name": name, "components": components}}
}

// written counts the rows a write of a group makes.
func (f *deploymentGroupFixture) written() int {
	f.t.Helper()
	var n int
	require.NoError(f.t, f.rows.pool.QueryRow(f.t.Context(), `SELECT (SELECT count(*) FROM deployment_groups) + (SELECT count(*) FROM deployment_group_components)
		+ (SELECT count(*) FROM deployment_group_dependencies) + (SELECT count(*) FROM transition_history)`).Scan(&n))
	return n
}

// fieldOf is the path of the first field a refusal names.
func (f *deploymentGroupFixture) fieldOf(user, path, body string) string {
	f.t.Helper()
	r := as(f.t, user).do(http.MethodPost, f.base+path, body)
	f.note(r.body)
	data, _ := r.body["data"].(map[string]any)
	list, _ := data["errors"].([]any)
	if errs, ok := r.body["errors"].([]any); ok {
		ext, _ := errs[0].(map[string]any)["extensions"].(map[string]any)
		list, _ = ext["errors"].([]any)
	}
	require.NotEmpty(f.t, list, "%v", r.body)
	field, _ := list[0].(map[string]any)["field"].(string)
	return field
}

// frontends is the number of ingress frontends stored for a component, -1 for a stored null.
func (f *deploymentGroupFixture) frontends(group, component string) int {
	f.t.Helper()
	var n int
	require.NoError(f.t, f.rows.pool.QueryRow(f.t.Context(), `SELECT CASE WHEN jsonb_typeof(spec->'Deployment'->'Frontends') = 'array'
		THEN jsonb_array_length(spec->'Deployment'->'Frontends') ELSE -1 END
		FROM deployment_group_components WHERE deployment_group_id = $1 AND name = $2`, group, component).Scan(&n))
	return n
}

const (
	createGroupMutation        = `mutation($input: CreateDeploymentGroupInput!) { createDeploymentGroup(input: $input) { ` + deploymentGroupFields + ` } }`
	addComponentMutation       = `mutation($id: UUID!, $input: AddDeploymentGroupComponentInput!) { addDeploymentGroupComponent(id: $id, input: $input) { ` + deploymentGroupFields + ` } }`
	removeComponentMutation    = `mutation($id: UUID!, $name: String!) { removeDeploymentGroupComponent(id: $id, name: $name) { ` + deploymentGroupFields + ` } }`
	terminateGroupMutation     = `mutation($id: UUID!) { terminateDeploymentGroup(id: $id) { ` + deploymentGroupFields + ` } }`
	bulkTerminateGroupMutation = `mutation($input: PartialBulkTerminateDeploymentGroupInput!) {
		partialBulkTerminateDeploymentGroup(input: $input) { successes { entityId desiredState } failed { id message } } }`
	purgeGroupMutation = `mutation($id: UUID!) { purgeDeploymentGroup(id: $id) { ` + deploymentGroupFields + ` } }`
)

//nolint:paralleltest // newDeploymentGroupFixture replaces the default logger
func TestServerWritesDeploymentGroups(t *testing.T) {
	f := newDeploymentGroupFixture(t)
	f.writer()
	f.secrets = append(f.secrets, environOfARequest)
	names := func(a answer) []string {
		t.Helper()
		require.Empty(t, a.code, "%v", a.data)
		out := []string{}
		for _, c := range a.data["components"].([]any) {
			out = append(out, c.(map[string]any)["name"].(string))
		}
		return out
	}

	// A refused create leaves no row and no history.
	rows := f.written()
	rest := f.createBody("refused", f.component(groupComponent{name: "db", ports: true}))
	gql := f.createInput("refused", f.component(groupComponent{name: "db", camel: true, ports: true}))
	for _, user := range []string{"monitor", "reader", "grouponly", "outsider"} {
		r := f.rest(user, http.MethodPost, "deployment-groups", rest)
		require.Equal(t, http.StatusForbidden, r.status, "%s: %v", user, r.data)
		require.NotEmpty(t, f.gql(user, createGroupMutation, gql).code, user)
	}

	// A refusal names the field of the component.
	unknown := []any{map[string]any{"ingress_gateway_group_id": uuid.Must(uuid.NewV7()).String(), "target_port": 8000}}
	unknownGQL := []any{map[string]any{"ingressGatewayGroupId": uuid.Must(uuid.NewV7()).String(), "targetPort": 8000}}
	reserved := map[string]any{"BACKENDAI_COMPONENT_DB_HOST": environOfARequest}
	require.Equal(t, "components[0].ingress_frontends[0].ingress_gateway_group_id", f.fieldOf("admin", "/v2/deployment-groups",
		f.createBody("bad", f.component(groupComponent{name: "db", ports: true, frontends: unknown}))))
	require.Equal(t, "components[0].deployment.initial_revision.environ", f.fieldOf("admin", "/v2/deployment-groups",
		f.createBody("bad", f.component(groupComponent{name: "db", ports: true, environ: reserved}))))
	require.Equal(t, "components[0].ingressFrontends[0].ingressGatewayGroupId", f.fieldOf("admin", "/admin/gql", f.body(map[string]any{
		"query": createGroupMutation, "variables": f.createInput("bad", f.component(groupComponent{name: "db", camel: true, ports: true, frontends: unknownGQL})),
	})))
	require.Equal(t, "components[0].deployment.initialRevision.environ", f.fieldOf("admin", "/admin/gql", f.body(map[string]any{
		"query": createGroupMutation, "variables": f.createInput("bad", f.component(groupComponent{name: "db", camel: true, ports: true, environ: reserved})),
	})))
	// A component takes one kind.
	none := f.component(groupComponent{name: "db", ports: true})
	delete(none, "deployment")
	r := f.rest("admin", http.MethodPost, "deployment-groups", f.createBody("bad", none))
	require.Equal(t, http.StatusBadRequest, r.status, "%v", r.data)
	require.Equal(t, rows, f.written())

	// An empty list of addresses is none; one left out is stored as not specified, the default.
	created := f.rest("writer", http.MethodPost, "deployment-groups", f.createBody("made",
		f.component(groupComponent{name: "db", ports: true}),
		f.component(groupComponent{name: "web", ports: true, frontends: []any{}, dependsOn: []any{"db"}})))
	require.Equal(t, http.StatusCreated, created.status, "%v", created.data)
	require.Equal(t, "creating", created.data["state"])
	made := created.data["id"].(string)
	require.Equal(t, -1, f.frontends(made, "db"))
	require.Equal(t, 0, f.frontends(made, "web"))
	second := f.gql("writer", createGroupMutation, f.createInput("second",
		f.component(groupComponent{name: "db", camel: true, ports: true, frontends: []any{}}),
		f.component(groupComponent{name: "web", camel: true, ports: true, dependsOn: []any{"db"}})))
	require.Equal(t, []string{"db", "web"}, names(second))
	other := second.data["id"].(string)
	require.Equal(t, 0, f.frontends(other, "db"))
	require.Equal(t, -1, f.frontends(other, "web"))

	// A model deployment component reads the model definition of its folder or variant.
	model := f.world.ModelInput(t)
	revision := func(key func(rest, gql string) string) map[string]any {
		return map[string]any{
			key("image_id", "imageId"):                    model.Revision.ImageID.String(),
			key("runtime_variant_id", "runtimeVariantId"): model.Revision.RuntimeVariantID.String(),
			key("model_mount_config", "modelMountConfig"): map[string]any{key("vfolder_id", "vfolderId"): model.Revision.ModelMount.VFolderID.String()},
		}
	}
	restKey, gqlKey := func(rest, _ string) string { return rest }, func(_, gql string) string { return gql }
	modelBody := func(key func(rest, gql string) string, name string) map[string]any {
		return map[string]any{"name": name, key("model_deployment", "modelDeployment"): map[string]any{
			key("resource_group_id", "resourceGroupId"): f.world.Group.String(), "name": "of-" + name, key("initial_revision", "initialRevision"): revision(key),
		}}
	}
	served := f.rest("admin", http.MethodPost, "deployment-groups", f.createBody("models", modelBody(restKey, "serve")))
	require.Equal(t, http.StatusCreated, served.status, "%v", served.data)
	require.Equal(t, "model_deployment", served.data["components"].([]any)[0].(map[string]any)["kind"])
	servedGQL := f.gql("admin", createGroupMutation, f.createInput("models-gql", modelBody(gqlKey, "serve")))
	require.Equal(t, []string{"serve"}, names(servedGQL))
	require.Equal(t, "MODEL_DEPLOYMENT", servedGQL.data["components"].([]any)[0].(map[string]any)["kind"])

	// A component of a group still being created is removed.
	early := f.rest("writer", http.MethodPost, "deployment-groups", f.createBody("early",
		f.component(groupComponent{name: "db", ports: true}), f.component(groupComponent{name: "web"})))
	require.Equal(t, http.StatusCreated, early.status, "%v", early.data)
	removed := f.rest("writer", http.MethodPost, "deployment-groups/"+early.data["id"].(string)+"/components/web/remove", "")
	require.Equal(t, http.StatusOK, removed.status, "%v", removed.data)
	require.Len(t, removed.data["components"], 1)

	// The refusal of a list of a preset names the preset of the component of its kind.
	preset := f.rows.scan(`INSERT INTO deployment_revision_presets (runtime_variant_id, name, rank, image_id, resource_opts, environ, ingress_frontends_specified)
		VALUES ($1, 'refused', 1, $2, '{}', '{}', true) RETURNING id`, f.world.Variant, model.Revision.ImageID.UUID())
	f.exec(`INSERT INTO deployment_revision_preset_ingress_frontends (deployment_revision_preset_id, position, target_port, ingress_gateway_group_id)
		SELECT $1, 1, 9999, id FROM ingress_gateway_groups WHERE is_default AND purpose = 'authenticated'`, preset)
	presetBody := func(key func(rest, gql string) string) map[string]any {
		out := modelBody(key, "preset")
		spec := out[key("model_deployment", "modelDeployment")].(map[string]any)
		spec[key("initial_revision", "initialRevision")].(map[string]any)[key("revision_preset_id", "revisionPresetId")] = preset.String()
		return out
	}
	require.Equal(t, "components[0].model_deployment.initial_revision.revision_preset_id",
		f.fieldOf("admin", "/v2/deployment-groups", f.createBody("bad", presetBody(restKey))))
	require.Equal(t, "components[0].modelDeployment.initialRevision.revisionPresetId", f.fieldOf("admin", "/admin/gql", f.body(map[string]any{
		"query": createGroupMutation, "variables": f.createInput("bad", presetBody(gqlKey)),
	})))

	// A component is added to a ready group.
	add := func(name string) string {
		return f.body(map[string]any{"project_id": f.project.String(), "component": f.component(groupComponent{name: name, dependsOn: []any{"db"}})})
	}
	addGQL := func(id, name string) map[string]any {
		return map[string]any{"id": id, "input": map[string]any{"projectId": f.project.String(), "component": f.component(groupComponent{name: name, camel: true})}}
	}
	r = f.rest("writer", http.MethodPost, "deployment-groups/"+made+"/components", add("early"))
	require.Equal(t, http.StatusConflict, r.status, "%v", r.data)
	f.exec(`UPDATE deployment_groups SET state = 'ready' WHERE id = ANY($1::uuid[])`, []string{made, other})
	rows = f.written()
	for _, user := range []string{"monitor", "reader", "outsider"} {
		r = f.rest(user, http.MethodPost, "deployment-groups/"+made+"/components", add("refused"))
		require.Equal(t, http.StatusForbidden, r.status, "%s: %v", user, r.data)
		require.NotEmpty(t, f.gql(user, addComponentMutation, addGQL(made, "refused")).code, user)
		r = f.rest(user, http.MethodPost, "deployment-groups/"+made+"/components/web/remove", "")
		require.Equal(t, http.StatusForbidden, r.status, "%s: %v", user, r.data)
		require.NotEmpty(t, f.gql(user, removeComponentMutation, map[string]any{"id": made, "name": "web"}).code, user)
	}
	require.Equal(t, rows, f.written())
	// A refusal of an add names the component of the request.
	addBody := func(component map[string]any) string {
		return f.body(map[string]any{"project_id": f.project.String(), "component": component})
	}
	addQuery := func(component map[string]any) string {
		return f.body(map[string]any{"query": addComponentMutation, "variables": map[string]any{
			"id": made, "input": map[string]any{"projectId": f.project.String(), "component": component},
		}})
	}
	path := "deployment-groups/" + made + "/components"
	require.Equal(t, "component.ingress_frontends[0].ingress_gateway_group_id", f.fieldOf("admin", "/v2/"+path,
		addBody(f.component(groupComponent{name: "bad", ports: true, frontends: unknown}))))
	require.Equal(t, "component.ingressFrontends[0].ingressGatewayGroupId", f.fieldOf("admin", "/admin/gql",
		addQuery(f.component(groupComponent{name: "bad", camel: true, ports: true, frontends: unknownGQL}))))
	require.Equal(t, "component.deployment.initial_revision.environ", f.fieldOf("admin", "/v2/"+path,
		addBody(f.component(groupComponent{name: "bad", environ: reserved}))))
	require.Equal(t, "component.model_deployment.initial_revision.revision_preset_id",
		f.fieldOf("admin", "/v2/"+path, addBody(presetBody(restKey))))
	require.Equal(t, "component.modelDeployment.initialRevision.revisionPresetId",
		f.fieldOf("admin", "/admin/gql", addQuery(presetBody(gqlKey))))
	require.Equal(t, rows, f.written())
	added := f.rest("writer", http.MethodPost, "deployment-groups/"+made+"/components", add("job"))
	require.Equal(t, http.StatusCreated, added.status, "%v", added.data)
	require.Len(t, added.data["components"], 3)
	require.Equal(t, []string{"db", "web", "job"}, names(f.gql("writer", addComponentMutation, addGQL(other, "job"))))

	// A component another depends on stays; one with no deployment goes at once.
	r = f.rest("writer", http.MethodPost, "deployment-groups/"+made+"/components/db/remove", "")
	require.Equal(t, http.StatusConflict, r.status, "%v", r.data)
	require.NotEmpty(t, f.gql("writer", removeComponentMutation, map[string]any{"id": other, "name": "db"}).code)
	r = f.rest("writer", http.MethodPost, "deployment-groups/"+made+"/components/job/remove", "")
	require.Equal(t, http.StatusOK, r.status, "%v", r.data)
	require.Len(t, r.data["components"], 2)
	require.Equal(t, []string{"db", "web"}, names(f.gql("writer", removeComponentMutation, map[string]any{"id": other, "name": "job"})))
	r = f.rest("writer", http.MethodPost, "deployment-groups/"+made+"/components/job/remove", "")
	require.Equal(t, http.StatusNotFound, r.status, "%v", r.data)
	// One with a deployment is ended by the worker.
	for range 2 {
		r = f.rest("admin", http.MethodPost, "deployment-groups/"+f.svc+"/components/model/remove", "")
		require.Equal(t, http.StatusAccepted, r.status, "%v", r.data)
		require.Equal(t, "terminating", r.data["components"].([]any)[1].(map[string]any)["state"])
	}

	// A group that is not terminated is not purged.
	r = f.rest("writer", http.MethodPost, "deployment-groups/"+made+"/purge", "")
	require.Equal(t, http.StatusConflict, r.status, "%v", r.data)

	rows = f.written()
	for _, user := range []string{"monitor", "reader", "outsider"} {
		for _, action := range []string{"terminate", "purge"} {
			r = f.rest(user, http.MethodPost, "deployment-groups/"+made+"/"+action, "")
			require.Equal(t, http.StatusForbidden, r.status, "%s %s: %v", user, action, r.data)
		}
		require.NotEmpty(t, f.gql(user, terminateGroupMutation, map[string]any{"id": made}).code, user)
		require.NotEmpty(t, f.gql(user, purgeGroupMutation, map[string]any{"id": made}).code, user)
		bulk := f.gql(user, bulkTerminateGroupMutation, map[string]any{"input": map[string]any{"ids": []any{made}}})
		require.Len(t, bulk.data["failed"], 1, user)
	}
	require.Equal(t, rows, f.written())

	// A repeated termination changes nothing.
	for range 2 {
		r = f.rest("writer", http.MethodPost, "deployment-groups/"+made+"/terminate", "")
		require.Equal(t, http.StatusAccepted, r.status, "%v", r.data)
		require.Equal(t, "terminated", r.data["desired_state"])
		a := f.gql("writer", terminateGroupMutation, map[string]any{"id": other})
		require.Equal(t, "TERMINATED", a.data["desiredState"], a.code)
	}
	require.Equal(t, rows+2, f.written(), "one history row for each group")
	r = f.rest("writer", http.MethodPost, "deployment-groups/partial-bulk-terminate",
		f.body(map[string]any{"ids": []string{made, uuid.Must(uuid.NewV7()).String()}}))
	require.Equal(t, http.StatusAccepted, r.status, "%v", r.data)
	require.Len(t, r.data["successes"], 1)
	require.Len(t, r.data["failed"], 1)
	r = f.rest("writer", http.MethodPost, "deployment-groups/"+made+"/components", add("late"))
	require.Equal(t, http.StatusConflict, r.status, "%v", r.data)

	// The order is that of the request.
	for _, c := range []struct{ field, gql string }{{"name", "name"}, {"state", "state"}, {"updated_at", "updatedAt"}} {
		r = f.rest("admin", http.MethodPost, "deployment-groups/search", `{"order_by":[{"`+c.field+`":"asc"}]}`)
		require.Equal(t, http.StatusOK, r.status, "%s: %v", c.field, r.data)
		a := f.gql("admin", `query($o: [DeploymentGroupOrderBy!]) { adminDeploymentGroups(orderBy: $o) { items { id: entityId } } }`,
			map[string]any{"o": []any{map[string]any{c.gql: "ASC"}}})
		require.Equal(t, ids(t, r), ids(t, a), c.field)
	}

	// The worker ends the groups; a purge deletes the group.
	f.exec(`UPDATE deployment_groups SET state = 'terminated', terminated_at = now() WHERE id = ANY($1::uuid[])`, []string{made, other})
	r = f.rest("writer", http.MethodPost, "deployment-groups/"+made+"/purge", "")
	require.Equal(t, http.StatusOK, r.status, "%v", r.data)
	require.Equal(t, "made", r.data["name"])
	r = f.rest("admin", http.MethodPost, "deployment-groups/"+made+"/purge", "")
	require.Equal(t, http.StatusNotFound, r.status, "%v", r.data)
	require.Equal(t, "second", f.gql("writer", purgeGroupMutation, map[string]any{"id": other}).data["name"])
	require.True(t, strings.HasSuffix(f.gql("admin", purgeGroupMutation, map[string]any{"id": other}).code, "not-found"))

	f.noSecrets()
}

// The creation of a component takes no public setting, port of the route, recipe or address
// list of its own: REST answers bad request whatever the value, as the decoder would drop
// them, and GraphQL has no such field.
//
//nolint:paralleltest // newDeploymentGroupFixture replaces the default logger
func TestServerRefusesTheRemovedInputsOfADeploymentGroupComponent(t *testing.T) {
	f := newDeploymentGroupFixture(t)
	f.writer()
	rows := f.written()
	paths := func(path, body string) []string {
		t.Helper()
		r := as(t, "admin").do(http.MethodPost, f.base+path, body)
		require.Equal(t, http.StatusBadRequest, r.status, "%v", r.body)
		data, _ := r.body["data"].(map[string]any)
		list, _ := data["errors"].([]any)
		out := []string{}
		for _, item := range list {
			field, _ := item.(map[string]any)["field"].(string)
			out = append(out, field)
		}
		return out
	}
	with := func(kind, field string, value any, camel bool) map[string]any {
		out := f.component(groupComponent{name: "db", camel: camel, ports: true})
		spec := out["deployment"].(map[string]any)
		if kind != "deployment" {
			delete(out, "deployment")
			out[kind] = spec
		}
		spec[field] = value
		return out
	}
	group := "/v2/deployment-groups"
	add := group + "/" + uuid.Must(uuid.NewV7()).String() + "/components"
	for _, c := range []struct {
		field string
		value any
	}{{"open_to_public", false}, {"open_to_public", nil}, {"route_port", nil}, {"recipe", nil}, {"ingress_frontends", []any{}}} {
		for _, kind := range []string{"deployment", "model_deployment"} {
			component := with(kind, c.field, c.value, false)
			require.Equal(t, []string{"components[0]." + kind + "." + c.field},
				paths(group, f.createBody("bad", component)), "%s %s", kind, c.field)
			require.Equal(t, []string{"component." + kind + "." + c.field},
				paths(add, f.body(map[string]any{"project_id": f.project.String(), "component": component})), "%s %s", kind, c.field)
		}
	}
	// A name matches in any case, as for the decoder, and every item is read.
	require.Equal(t, []string{"components[1].deployment.route_port"}, paths(group, f.createBody("bad",
		f.component(groupComponent{name: "web", ports: true}), with("deployment", "Route_Port", 8000, false))))
	for field, value := range map[string]any{"openToPublic": false, "routePort": 8000, "recipe": nil, "ingressFrontends": []any{}} {
		component := with("deployment", field, value, true)
		for query, variables := range map[string]map[string]any{
			createGroupMutation: f.createInput("bad", component),
			addComponentMutation: {"id": uuid.Must(uuid.NewV7()).String(), "input": map[string]any{
				"projectId": f.project.String(), "component": component,
			}},
		} {
			r := as(t, "admin").do(http.MethodPost, f.base+"/admin/gql", f.body(map[string]any{"query": query, "variables": variables}))
			require.Equal(t, http.StatusUnprocessableEntity, r.status, "%s: %v", field, r.body)
			require.Contains(t, f.body(r.body), field)
		}
	}
	require.Equal(t, rows, f.written())
}
